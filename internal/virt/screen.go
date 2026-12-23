package virt

import (
	"encoding/xml"
	"errors"
	"fmt"
	"net"
)

// screen is where the VNC server of a running virtual machine listens.
type screen struct {
	network, address string
}

func findScreen(desc string) (screen, error) {
	var dom struct {
		Graphics []struct {
			Type   string `xml:"type,attr"`
			Port   int    `xml:"port,attr"`
			Socket string `xml:"socket,attr"`
			Listen []struct {
				Type    string `xml:"type,attr"`
				Address string `xml:"address,attr"`
				Socket  string `xml:"socket,attr"`
			} `xml:"listen"`
		} `xml:"devices>graphics"`
	}
	if err := xml.Unmarshal([]byte(desc), &dom); err != nil {
		return screen{}, err
	}
	found := false
	for _, g := range dom.Graphics {
		if g.Type != "vnc" {
			continue
		}
		found = true
		if g.Socket != "" {
			return screen{"unix", g.Socket}, nil
		}
		host := "127.0.0.1"
		for _, l := range g.Listen {
			if l.Type == "socket" && l.Socket != "" {
				return screen{"unix", l.Socket}, nil
			}
			if l.Address != "" && l.Address != "0.0.0.0" && l.Address != "::" {
				host = l.Address
			}
		}
		if g.Port > 0 {
			return screen{"tcp", net.JoinHostPort(host, fmt.Sprint(g.Port))}, nil
		}
	}
	if !found {
		return screen{}, errors.New("this virtual machine has no VNC screen")
	}
	return screen{}, errors.New("it is not running")
}
