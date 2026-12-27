package api

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gorilla/websocket"

	"yrm_vm/internal/auth"
	"yrm_vm/internal/db"
	"yrm_vm/internal/virt"
)

// fakeHost has one virtual machine whose screen sends back what it gets.
type fakeHost struct {
	mu      sync.Mutex
	state   string
	down    bool
	hang    chan struct{} // libvirt does not answer until it is closed
	busy    bool
	changed func()
}

func (f *fakeHost) Changing() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.busy
}

func (f *fakeHost) Version() (string, error) { return "11.3.0", nil }

func (f *fakeHost) List() ([]virt.VM, error) {
	f.mu.Lock()
	hang := f.hang
	f.mu.Unlock()
	if hang != nil {
		<-hang
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.down {
		return nil, errors.New("cannot reach libvirt")
	}
	return []virt.VM{{ID: "a", Name: "test", State: f.state, CPUs: 1, Memory: 512 << 20}}, nil
}

func (f *fakeHost) Do(id, action string) error {
	if id != "a" {
		return virt.ErrNotFound
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	switch action {
	case "start":
		if f.state == virt.Running {
			return errors.New("domain is already running")
		}
		f.state = virt.Running
	case "off":
		f.state = virt.Off
	default:
		return virt.ErrAction
	}
	return nil
}

func (f *fakeHost) Screen(string) (net.Conn, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state != virt.Running {
		return nil, errors.New("it is not running")
	}
	a, b := net.Pipe()
	go func() { _, _ = io.Copy(b, b) }()
	return a, nil
}

func (f *fakeHost) Picture(string) ([]byte, error) { return []byte("jpeg"), nil }

func (f *fakeHost) Options() (virt.Options, error) { return virt.Options{CPUs: 4}, nil }

func (f *fakeHost) Create(s virt.Spec) (string, error) {
	if s.Name == "" {
		return "", virt.Invalid("no name")
	}
	return "b", nil
}

func (f *fakeHost) Config(string) (virt.Config, error) { return virt.Config{CPUs: 1}, nil }

func (f *fakeHost) Edit(_ string, want virt.Config) error {
	if want.CPUs < 1 {
		return virt.Invalid("no CPU")
	}
	return nil
}

func (f *fakeHost) Disks(string) ([]virt.Disk, error) { return []virt.Disk{{Path: "/d/a.qcow2"}}, nil }

func (f *fakeHost) Delete(_ string, confirmed []string) error {
	if len(confirmed) != 1 || confirmed[0] != "/d/a.qcow2" {
		return virt.Invalid("its disks have changed")
	}
	return nil
}

func (f *fakeHost) Snapshots(string) ([]virt.Snapshot, error) {
	return []virt.Snapshot{{Name: "clean"}}, nil
}

func (f *fakeHost) CreateSnapshot(_, name string) error { return known(name, "new") }

func (f *fakeHost) RestoreSnapshot(_, name string) error { return known(name, "clean") }

func (f *fakeHost) DeleteSnapshot(_, name string) error { return known(name, "clean") }

func (f *fakeHost) Job() *virt.Job { return &virt.Job{ID: 7, Kind: "export"} }

func (f *fakeHost) Cancel(id int) error {
	if id != 7 {
		return virt.Invalid("wrong job")
	}
	return nil
}

func (f *fakeHost) Exports() ([]virt.File, error) { return []virt.File{{Name: "a.tar"}}, nil }

func (f *fakeHost) Export(id string) error { return known(id, "a") }

func (f *fakeHost) Inspect(file string) (virt.Package, error) { return virt.Package{Name: file}, nil }

func (f *fakeHost) Import(file, name string) error { return known(file+name, "a.tarb") }

func known(name, want string) error {
	if name != want {
		return virt.Invalid("wrong name")
	}
	return nil
}

type client struct {
	t    *testing.T
	base string
	http *http.Client
	csrf string
}

func (c *client) do(method, path string, body, into any) int {
	c.t.Helper()
	b, _ := json.Marshal(body)
	req, _ := http.NewRequest(method, c.base+path, strings.NewReader(string(b)))
	req.Header.Set("X-CSRF-Token", c.csrf)
	res, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer res.Body.Close()
	if into != nil {
		if err := json.NewDecoder(res.Body).Decode(into); err != nil {
			c.t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return res.StatusCode
}

func (c *client) signIn(path string) {
	c.t.Helper()
	var out struct{ CSRFToken string }
	if code := c.do("POST", path, map[string]any{"username": "me", "password": "long-password", "remember": true}, &out); code != 200 {
		c.t.Fatalf("%s: %d", path, code)
	}
	c.csrf = out.CSRFToken
}

func (c *client) dial(path, origin string) (*websocket.Conn, *http.Response, error) {
	d := websocket.Dialer{Jar: c.http.Jar, HandshakeTimeout: 3 * time.Second}
	h := http.Header{}
	if origin != "" {
		h.Set("Origin", origin)
	}
	return d.Dial("ws"+strings.TrimPrefix(c.base, "http")+path, h)
}

func start(t *testing.T) (*fakeHost, func() *client) {
	t.Helper()
	store, err := db.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	host := &fakeHost{state: virt.Off}
	app := New(store, auth.NewManager(store), fstest.MapFS{"index.html": {Data: []byte("page")}}, func(changed func()) Host {
		host.changed = changed
		return host
	})
	ts := httptest.NewServer(app)
	t.Cleanup(func() { app.Close(); ts.Close(); store.Close() })
	return host, func() *client {
		jar, _ := cookiejar.New(nil)
		return &client{t: t, base: ts.URL, http: &http.Client{Jar: jar}}
	}
}

func TestNeedsSignIn(t *testing.T) {
	_, dial := start(t)
	c := dial()
	c.signIn("/api/auth/setup")
	stranger := dial()
	if code := stranger.do("POST", "/api/vms/a/start", nil, nil); code != 401 {
		t.Errorf("start: %d", code)
	}
	if code := stranger.do("GET", "/api/events", nil, nil); code != 401 {
		t.Errorf("events: %d", code)
	}
	if code := stranger.do("GET", "/api/vms/a/picture", nil, nil); code != 401 {
		t.Errorf("picture: %d", code)
	}
	if _, res, err := stranger.dial("/api/vms/a/screen", ""); err == nil || res.StatusCode != 401 {
		t.Error("the screen opened without signing in")
	}
	if code := stranger.do("POST", "/api/auth/setup", map[string]string{"username": "x", "password": "long-password"}, nil); code != 403 {
		t.Errorf("second setup: %d", code)
	}
	c.csrf = ""
	if code := c.do("POST", "/api/vms/a/start", nil, nil); code != 403 {
		t.Errorf("without the CSRF token: %d", code)
	}
}

func TestActions(t *testing.T) {
	_, dial := start(t)
	c := dial()
	c.signIn("/api/auth/setup")
	for _, s := range []struct {
		path string
		want int
	}{
		{"a/start", 200}, {"a/start", 502}, {"a/explode", 404}, {"b/start", 404}, {"a/off", 200},
	} {
		if code := c.do("POST", "/api/vms/"+s.path, nil, nil); code != s.want {
			t.Errorf("%s: %d, want %d", s.path, code, s.want)
		}
	}
}

func TestCreateAndDelete(t *testing.T) {
	_, dial := start(t)
	stranger := dial()
	c := dial()
	c.signIn("/api/auth/setup")
	for _, s := range []struct {
		who          *client
		method, path string
		body         any
		want         int
	}{
		{stranger, "POST", "/api/vms", virt.Spec{Name: "b"}, 401},
		{stranger, "DELETE", "/api/vms/a", nil, 401},
		{stranger, "GET", "/api/options", nil, 401},
		{c, "GET", "/api/options", nil, 200},
		{c, "POST", "/api/vms", virt.Spec{Name: "b"}, 200},
		{c, "POST", "/api/vms", virt.Spec{}, 400},
		{stranger, "PUT", "/api/vms/a/config", virt.Config{CPUs: 1}, 401},
		{c, "GET", "/api/vms/a/config", nil, 200},
		{c, "PUT", "/api/vms/a/config", virt.Config{CPUs: 1}, 200},
		{c, "PUT", "/api/vms/a/config", virt.Config{}, 400},
		{stranger, "GET", "/api/vms/a/snapshots", nil, 401},
		{stranger, "POST", "/api/vms/a/snapshots/restore", map[string]string{"name": "clean"}, 401},
		{c, "GET", "/api/vms/a/snapshots", nil, 200},
		{c, "POST", "/api/vms/a/snapshots", map[string]string{"name": "new"}, 200},
		{c, "POST", "/api/vms/a/snapshots/restore", map[string]string{"name": "clean"}, 200},
		{c, "POST", "/api/vms/a/snapshots/restore", map[string]string{"name": "gone"}, 400},
		{c, "DELETE", "/api/vms/a/snapshots", map[string]string{"name": "clean"}, 200},
		{stranger, "GET", "/api/exports", nil, 401},
		{stranger, "POST", "/api/vms/a/export", nil, 401},
		{stranger, "POST", "/api/import", map[string]string{}, 401},
		{c, "GET", "/api/exports", nil, 200},
		{c, "POST", "/api/vms/a/export", nil, 200},
		{c, "POST", "/api/vms/b/export", nil, 400},
		{c, "GET", "/api/import?file=a.tar", nil, 200},
		{c, "POST", "/api/import", map[string]string{"file": "a.tar", "name": "b"}, 200},
		{c, "POST", "/api/job/cancel", map[string]int{"id": 7}, 200},
		{c, "POST", "/api/job/cancel", map[string]int{"id": 6}, 400},
		{c, "DELETE", "/api/vms/a", map[string]any{}, 400},
		{c, "DELETE", "/api/vms/a", map[string]any{"disks": []string{"/d/a.qcow2"}}, 200},
	} {
		if code := s.who.do(s.method, s.path, s.body, nil); code != s.want {
			t.Errorf("%s %s %v: %d, want %d", s.method, s.path, s.body, code, s.want)
		}
	}
}

func TestEvents(t *testing.T) {
	host, dial := start(t)
	c := dial()
	c.signIn("/api/auth/setup")
	res, err := c.http.Get(c.base + "/api/events")
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	lines := make(chan string, 20)
	go func() {
		sc := bufio.NewScanner(res.Body)
		for sc.Scan() {
			lines <- sc.Text()
		}
	}()
	wait := func(part string) {
		t.Helper()
		for {
			select {
			case l := <-lines:
				if strings.Contains(l, part) {
					return
				}
			case <-time.After(2 * time.Second):
				t.Fatalf("no %s", part)
			}
		}
	}
	wait(`"state":"off"`)
	c.do("POST", "/api/vms/a/start", nil, nil)
	wait(`"state":"running"`)
	host.mu.Lock()
	host.down = true
	host.mu.Unlock()
	host.changed()
	wait(`"error":"cannot reach libvirt"`)
}

func TestHang(t *testing.T) {
	defer func(d time.Duration) { patience = d }(patience)
	patience = 50 * time.Millisecond
	host := &fakeHost{state: virt.Running}
	s := &Server{host: host, asking: make(chan struct{}, 1)}
	set := func(hang chan struct{}, busy bool) {
		host.mu.Lock()
		defer host.mu.Unlock()
		host.hang, host.busy = hang, busy
	}
	hang := make(chan struct{})
	set(hang, false)
	if got := s.state(); got.Error != "libvirt does not answer" || got.VMs == nil {
		t.Errorf("at the start: %+v", got)
	}
	set(nil, false)
	close(hang)
	time.Sleep(20 * time.Millisecond)
	if got := s.state(); got.Error != "" || len(got.VMs) != 1 {
		t.Errorf("answers: %+v", got)
	}
	hang = make(chan struct{})
	set(hang, true)
	if got := s.state(); got.Error != "" || len(got.VMs) != 1 {
		t.Errorf("during a snapshot: %+v", got)
	}
	set(hang, false)
	for range 3 {
		if got := s.state(); got.Error == "" || got.Job == nil {
			t.Errorf("hangs: %+v", got)
		}
	}
	set(nil, false)
	close(hang)
	time.Sleep(20 * time.Millisecond)
	if got := s.state(); got.Error != "" {
		t.Errorf("answers again: %+v", got)
	}
}

func TestScreen(t *testing.T) {
	_, dial := start(t)
	c := dial()
	c.signIn("/api/auth/setup")
	if _, _, err := c.dial("/api/vms/a/screen", "http://evil.example"); err == nil {
		t.Error("another site could open the screen")
	}
	ws, _, err := c.dial("/api/vms/a/screen", c.base)
	if err != nil {
		t.Fatal(err)
	}
	var closed *websocket.CloseError
	if _, _, err := ws.ReadMessage(); !errors.As(err, &closed) || closed.Text != "it is not running" {
		t.Errorf("screen of a stopped machine: %v", err)
	}
	c.do("POST", "/api/vms/a/start", nil, nil)
	if ws, _, err = c.dial("/api/vms/a/screen", c.base); err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	_ = ws.WriteMessage(websocket.BinaryMessage, []byte("RFB"))
	_ = ws.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, data, err := ws.ReadMessage(); err != nil || string(data) != "RFB" {
		t.Errorf("echo: %q %v", data, err)
	}
}

func TestFrameAncestors(t *testing.T) {
	for list, want := range map[string]string{
		"":                                      "",
		"http://10.0.0.2:10443/":                " http://10.0.0.2:10443",
		"https://a.example, http://b.example:1": " https://a.example http://b.example:1",
		"* http://* a.example javascript:x http://a;script-src": "",
	} {
		if got := readFrameAncestors(list); got != want {
			t.Errorf("%q = %q, want %q", list, got, want)
		}
	}
}
