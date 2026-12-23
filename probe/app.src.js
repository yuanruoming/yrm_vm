import RFB from '@novnc/novnc'

const $ = (id) => document.getElementById(id)
let rfb = null
let shown = ''

function status(text, ok) {
  $('status').textContent = text
  $('status').className = ok ? 'ok' : 'bad'
}

async function call(method, path) {
  const res = await fetch(path, { method })
  const data = await res.json().catch(() => ({ error: `HTTP ${res.status}` }))
  if (!res.ok) throw new Error(data.error)
  return data
}

function button(text, enabled, run) {
  const b = document.createElement('button')
  b.textContent = text
  b.disabled = !enabled
  b.onclick = async () => {
    b.disabled = true
    try {
      await run()
    } catch (e) {
      alert(e.message)
    }
    shown = ''
    refresh()
  }
  return b
}

function draw(vms) {
  const now = JSON.stringify(vms)
  if (now === shown) return
  shown = now
  $('vms').replaceChildren(...vms.map((vm) => {
    const row = document.createElement('div')
    row.className = 'vm'
    const name = document.createElement('b')
    name.textContent = vm.name
    const info = document.createElement('span')
    info.textContent = vm.screen ? `${vm.state} · ${vm.screen}` : vm.state
    const path = `/api/vm/${encodeURIComponent(vm.name)}`
    row.append(name, info,
      button('Start', vm.state === 'off', () => call('POST', `${path}/start`)),
      button('Force off', vm.state !== 'off', () => call('POST', `${path}/off`)),
      button('Connect', !!vm.screen, () => connect(vm.name)))
    return row
  }))
  if (!vms.length) $('vms').textContent = 'No virtual machines yet.'
}

function connect(name) {
  rfb?.disconnect()
  $('screen').replaceChildren()
  const url = `${location.protocol === 'https:' ? 'wss' : 'ws'}://${location.host}/api/vm/${encodeURIComponent(name)}/screen`
  const mine = new RFB($('screen'), url)
  rfb = mine
  mine.scaleViewport = true
  $('name').textContent = `${name}: connecting…`
  $('bar').hidden = false
  mine.addEventListener('connect', () => {
    $('name').textContent = `${name}: connected`
    mine.focus()
  })
  mine.addEventListener('disconnect', () => {
    if (rfb === mine) $('name').textContent = `${name}: disconnected`
  })
}
$('cad').onclick = () => rfb?.sendCtrlAltDel()
$('close').onclick = () => rfb?.disconnect()

async function refresh() {
  try {
    const s = await call('GET', '/api/state')
    status(`libvirt ${s.libvirt} connected`, true)
    draw(s.vms)
    $('events').textContent = s.events.toReversed().join('\n')
  } catch (e) {
    status(`libvirt failed: ${e.message}`, false)
  }
}
refresh()
setInterval(refresh, 2000)
