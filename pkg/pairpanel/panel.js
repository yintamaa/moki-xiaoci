// The original local Node only understands typed pair requests. Check the
// public locator (first six characters, pkg/pairing.Invite) here too so a
// hot-updated Hub can safely keep serving that Node until a full restart.
export function matchesNearbyCode(raw, address) {
  const code = raw.trim().toUpperCase().replace(/[- ]/g, '').replace(/O/g, '0').replace(/[IL]/g, '1')
  if (!/^[0-9A-HJKMNP-TV-Z]{12}$/.test(code)) return false
  const alphabet = '0123456789ABCDEFGHJKMNPQRSTVWXYZ'
  const unpack = part => [...part].reduce((n, c) => n * 32 + alphabet.indexOf(c), 0)
  if (unpack(code.slice(6)) >= 1_000_000_000) return false
  let offset = unpack(code.slice(0, 5))
  const port = 32160 + alphabet.indexOf(code[5])
  for (const [start, size] of [[0x0a000000, 1<<24], [0xc0a80000, 1<<16], [0xac100000, 1<<20], [0x64400000, 1<<22]]) {
    if (offset < size) {
      const ip = [24, 16, 8, 0].map(shift => ((start + offset) >>> shift) & 255).join('.')
      return address === 'https://' + ip + ':' + port
    }
    offset -= size
  }
  return false
}

// Discovery conveys a target, never an authorization. Require the same live
// binding after every refresh, even when both rows have identical names.
export function personalMethod(row) {
  const digest = /^[0-9a-f]{64}$/
  return row.Path === 'tailscale' && digest.test(row.Device) &&
    (row.Method === 'personal' && digest.test(row.Pin) || row.Method === 'personal-legacy' && !row.Pin)
}

export function samePersonalHub(row, selected) {
  return personalMethod(row) && ['ID','Address','Device','Pin','Method','Display','Machine'].every(k => row[k] === selected?.[k])
}

export function newPersonalPeer(v, previous, target) {
  return v.Peers?.filter(p => p.ID && !previous.Peers?.some(old => old.ID === p.ID) &&
    (p.Address === target || p.Routes?.Tailscale === target)).length === 1
}

// The name shared by a computer helps its owner recognize it. Keep its
// registration and pairing identity available when granting or revoking.
export function pairedDevice(peer) {
  const display = !peer.Mobile && typeof peer.Computer === 'string' && peer.Computer.trim()
  return { title:display || peer.Name, registration:display && display !== peer.Name ? peer.Name : '' }
}

const savedKey = id => 'moki.saved-hub-note.' + id
export function savedTitle(peer, read) {
  // The display name copied at discovery may since have changed or been
  // hidden. Only a nickname chosen on this computer overrides a live name.
  try {
    const ref = JSON.parse(read(savedKey(peer.ID)) || 'null')
    const note = ref?.key?.startsWith('moki.hub-note.') && read(ref.key)?.trim()
    if (note) return note
  } catch { /* An unavailable note cannot hide the verified name. */ }
  return pairedDevice(peer).title
}

// Pairing and choosing a workspace are distinct operations. Only chain them
// for a confirmed join and the exact peer saved by that request. A discovery
// name, a matching address, and a diff of the peer list are all insufficient.
export function savedDesktop(a, before, v) {
  const id = v.SavedPeerID
  if (!before?.WorkbenchCapable || !v.WorkbenchCapable || !v.Embedded || v.Role !== 'node' ||
      !id || ['local', 'legacy', 'off'].includes(id) || !v.Peers?.some(p => p.ID === id && !p.Mobile) ||
      v.Active !== before.Active || !!v.TasksOnly !== !!before.TasksOnly) return
  if (a.Op === 'personal') return a.Workbench ? id : undefined
  if (['confirm', 'confirm-personal'].includes(a.Op) &&
      before.Requests?.some(q => q.Key === a.ID && q.ID === id && !q.Mobile)) return id
}

export function desktopPath(v, status) {
  const scope = v.DesktopScope
  if (!v.Embedded || !v.WorkbenchCapable || v.TasksOnly || !/^[0-9a-f]{32}$/.test(scope) ||
      status?.scope !== scope || status.state !== 'ready' || status.tasksOnly) return
  return '/desk/' + scope + '/'
}

// Joining is contingent on workspace access. A saved pairing alone only
// authorizes receiving tasks, which the user must choose separately.
export function desktopSwitch(view, id, tasksOnly = false) {
  const action = {Op:'switch', ID:id}
  if (view?.Role !== 'node' || !view.Embedded || !view.WorkbenchCapable || ['local', 'legacy', 'off'].includes(id)) return action
  return tasksOnly ? {...action, TasksOnly:true} : {...action, TasksOnly:false, Workbench:true}
}

// Pairing, grants and switching can all be refused by the same workspace
// check. Keep the specific next step even if readPanel already translated it.
const workspaceErrors = [
  {zh:'这台电脑已经加入其他工作台。请让新电脑直接加入保存会话的电脑。',
    en:'This computer has already joined another workspace. Connect the new computer directly to the computer where the sessions are saved.'},
  {zh:'选中的电脑已经加入其他工作台。请直接选择保存会话的电脑。',
    en:'The selected computer has already joined another workspace. Choose the computer where the sessions are saved.'},
  {zh:'其他电脑已获准访问本机工作台。请让新电脑加入这里。如需更换主电脑，请先在已配对设备关闭其他电脑的工作台访问。',
    en:'Other computers can access this workspace. Have the new computer join here. To change the primary computer, first turn off workspace access for the other computers under Paired devices.'},
  {zh:'暂时无法核对工作台，请稍后重试。',
    en:'Unable to verify the workspace. Try again shortly.'},
  {zh:'选中的电脑还未允许访问工作台。请在那台电脑的已配对设备中允许访问工作台，再回来加入。只想接任务可在高级与详情中选择只接任务。',
    en:'The selected computer has not granted workspace access. On that computer, allow workspace access under Paired devices, then return here to join. To receive tasks only, select Tasks only under Advanced and details.'},
  {zh:'选中的电脑还不支持共享工作台。请先在那台电脑上更新小刺。',
    en:'The selected computer does not support shared workspaces yet. Update Moki on that computer first.'},
]
const workspaceError = error => workspaceErrors.find(({zh,en}) => error === zh || error === en)

// Re-read after a failed switch. A lost reply alone cannot tell us who
// receives tasks, and transport errors are not useful instructions.
export function switchFailure(error, before, current, target, tasksOnly) {
  const reason = workspaceError(error)
  if (reason && (!current || current.Active === before)) return reason
  if (!current) return {zh:'暂时无法确认本机连接的工作台，请刷新查看。', en:'Unable to verify the task source. Refresh to check.'}
  if (current.Active === target && tasksOnly !== undefined) {
    if (!current.WorkbenchCapable) return {zh:'请完全退出并重新打开本机的小刺，再检查工作台连接。', en:'Quit and reopen Moki on this computer, then check the connection.'}
    return current.TasksOnly ? {zh:'目前只接任务。需要查看会话时，请点「加入工作台」。', en:'Tasks only. To view sessions, choose Join workspace.'}
      : {zh:'已选择这个工作台。请点「打开工作台」检查访问权限。', en:'Workspace selected. Choose Open workspace to check access.'}
  }
  if (current.Active === target) return {zh:'已更改给本机派任务的工作台，请查看连接状态。', en:'The task source changed. Check the connection status.'}
  if (current.Active !== before) return {zh:'其他页面已切换本机连接的工作台，请重新选择。', en:'The task source changed elsewhere. Choose again.'}
  if (/审批|处理会话|处理请求|接管的会话/.test(error))
    return {zh:'本机任务来源未变。请等待任务和审批结束，断开已接管的会话后再切换。', en:'No change. Finish tasks and approvals, and disconnect controlled sessions before switching.'}
  if (/已撤销|未获准|重新配对|未保存此 Hub|身份不符/.test(error))
    return {zh:'本机任务来源未变。请核对目标电脑，再通过「添加其他电脑」重新配对。', en:'No change. Check the target and pair again under Add a computer.'}
  return {zh:'本机任务来源未变。请检查电脑和网络后再试。', en:'No change. Check both computers and the network, then try again.'}
}

// The workbench supplies a shadow root and navigation. Standalone nodes use
// the same markup and actions, with their own page header and preferences.
export function mountPairPanel(root, routes) {
  const standalone = root === document
  const el = id => root.getElementById(id)
  const params = new URLSearchParams(location.search)
  const localNode = routes.nodeApi && (standalone ? params.get('node') === '1' : routes.node)
  const fromDesk = standalone && params.get('from') === 'desk'
  const lifetime = new AbortController()
  const endpoint = localNode ? routes.nodeApi : routes.api

  // Bind authored labels, never device names,
  // codes, URLs, input values or the body of a server response.
  const languageKey = 'life-agent.language.v1'
  let english = (routes.language || stored(languageKey)) === 'en'
  const ui = (zh, en) => english ? en : zh
  const desktopAccess = [
    '可查看消息、历史和会话，派发任务、审批、手动发送消息和文件，并管理项目、设置和渠道。默认还可从已连接电脑的个人文件夹和磁盘选用项目。保留电脑上的目录限制和系统审批。',
    'This includes messages, history, sessions, tasks, approvals, sending messages and files, and managing projects, settings and channels. By default this also lets you select projects from home folders and disks on connected computers. Folder restrictions and system approvals still apply.',
  ]
  const joinScope = [
    '加入后，本机将改为给这个工作台接任务，并默认打开它。对方可使用已共享的会话，默认可浏览本机个人文件夹和磁盘、创建项目并启用项目工具。原有会话和草稿留在原工作台。',
    'Joining sets this as the default workspace and source of tasks. It can use shared sessions and, by default, browse your home folder and disks, create projects and enable project tools. Existing sessions and drafts stay with their original workspace.',
  ]
  const labels = new Map()
  function bindText(node, zh, en) {
    const render = () => { node.data = ui(zh, en) }
    labels.set(node, render)
    render()
  }
  function caption(zh, en) {
    const text = document.createTextNode('')
    bindText(text, zh, en)
    return text
  }
  for (const node of root.querySelectorAll('[data-en]')) {
    const text = Array.from(node.childNodes).find(n => n.nodeType === Node.TEXT_NODE && n.data.trim())
    if (text) bindText(text, text.data, node.dataset.en)
  }
  const attributes = []
  for (const attr of ['aria-label', 'title', 'alt', 'placeholder']) {
    for (const node of root.querySelectorAll('[data-en-' + attr + ']')) {
      const zh = node.getAttribute(attr)
      attributes.push(() => node.setAttribute(attr, ui(zh, node.getAttribute('data-en-' + attr))))
    }
  }

  let lastView
  function setLanguage(useEnglish, save = false) {
    english = useEnglish
    const language = ui('zh-CN', 'en')
    if (standalone) {
      document.documentElement.lang = language
      const button = el('language')
      button.textContent = ui('EN', '中')
      button.lang = ui('en', 'zh-CN')
      button.title = ui('Switch to English', '切换到中文')
      button.setAttribute('aria-label', button.title)
    }
    for (const [node, render] of labels) {
      if (node.isConnected) render()
      else labels.delete(node)
    }
    for (const render of attributes) render()
    if (standalone) el('localeNotice').hidden = true
    if (save) {
      try { localStorage.setItem(languageKey, language) }
      catch { el('localeNotice').hidden = false }
    }
    if (lastView && !el('content').hidden) {
      paint(lastView)
      el('addressLabel').textContent = relay ? ui('中继地址', 'Relay address') : ui('工作台地址', 'Workspace address')
      el('legacyQr').textContent = showLegacy ? ui('多线路二维码', 'Multi-network QR code') : ui('旧版二维码', 'Legacy QR code')
    }
  }
  if (standalone) {
    el('language').onclick = () => setLanguage(!english, true)
    el('saveLanguage').onclick = () => setLanguage(english, true)
    window.addEventListener('storage', event => {
      if (event.key === languageKey || event.key === null) setLanguage(stored(languageKey) === 'en')
    })
  }
  setLanguage(english)

  function make(tag, text, cls = '') {
    const item = document.createElement(tag)
    item.className = cls
    if (text instanceof Text) item.append(text)
    else item.textContent = text
    return item
  }
  function icon(name) {
    const svg = document.createElementNS('http://www.w3.org/2000/svg', 'svg')
    const use = document.createElementNS(svg.namespaceURI, 'use')
    use.setAttribute('href', '#' + name)
    svg.append(use)
    svg.classList.add('icon')
    svg.setAttribute('aria-hidden', 'true')
    svg.setAttribute('viewBox', '0 0 24 24')
    return svg
  }
  function button(text, fn, cls) {
    const item = make('button', text, cls)
    item.type = 'button'
    item.onclick = fn
    return item
  }
  function stored(key) {
    try { return localStorage.getItem(key) || '' } catch { return '' }
  }
  if (standalone) {
    const dark = matchMedia('(prefers-color-scheme: dark)')
    function appearance() {
      let choice
      try { choice = JSON.parse(stored('life-agent.appearance.v1')) } catch { /* optional */ }
      const night = choice?.mode === 'dark' || (choice?.mode !== 'light' && dark.matches)
      const root = document.documentElement
      root.toggleAttribute('data-dark', night)
      const palette = { pine: ['#146751','#79d9b1'], bay: ['#165e9d','#86c6ff'], iris: ['#6843a3','#c7adff'], berry: ['#a13258','#ff9fbc'] }
      const accent = palette[choice?.color]
      if (Array.isArray(accent)) root.style.setProperty('--accent', accent[Number(night)])
      else root.style.removeProperty('--accent')
    }
    appearance()
    dark.addEventListener('change', appearance)
    window.addEventListener('storage', appearance)
  }
  function primaryClick(e) {
    return !(e.ctrlKey || e.metaKey || e.shiftKey || e.altKey || e.button)
  }
  for (const id of ['host-tab', 'node-tab']) {
    const link = el(id)
    const node = id === 'node-tab'
    if (!standalone) link.href = node ? routes.nodeHref : routes.hostHref
    else if (fromDesk) {
      const url = new URL(link.href)
      url.searchParams.set('from', 'desk')
      link.href = url.href
    }
    link.onclick = e => {
      if (!primaryClick(e)) return
      if (!standalone) {
        e.preventDefault()
        routes.navigate(node)
      } else if (link.hasAttribute('aria-current')) {
        e.preventDefault()
        window.scrollTo(0, 0)
      } else if (fromDesk) {
        // Role switches must not add browser history entries.
        e.preventDefault()
        location.replace(link.href)
      }
    }
  }
  if (fromDesk && el('back')) {
    el('back').onclick = e => {
      if (!primaryClick(e)) return
      e.preventDefault()
      window.close()
      setTimeout(() => location.replace(el('back').href), 250)
    }
  }

  // Keep only authored message strings when switching languages. Never retain
  // the action object, which can include a code or relay secret.
  const message = (zh, en) => ({zh, en})
  function notice(text, error = false) {
    const box = el('notice')
    box.toggleAttribute('data-error', error)
    labels.delete(box.firstChild)
    if (text?.zh) box.replaceChildren(caption(text.zh, text.en))
    else box.textContent = text
    if (text && (box.getBoundingClientRect().top < 66 || box.getBoundingClientRect().bottom > innerHeight)) {
      box.scrollIntoView({block:'nearest'})
    }
  }

  let expires = 0, boundHost = '', invitation = ''
  let currentQR = '', legacyQR = '', showLegacy = false, autoChanged = false
  const names = {lan:'局域网', tailscale:'Tailscale', relay:'公网中继'}
  const states = {online:'可用', offline:'不可达', checking:'检测中', unconfigured:'未配置', idle:'未启用', revoked:'授权失效'}
  function statusLabel(status) {
    if (!english) return status
    const captions = {
      局域网:'LAN', 公网中继:'Public relay', 可用:'Available', 不可达:'Unreachable', 检测中:'Checking',
      未配置:'Not configured', 未启用:'Off', 授权失效:'Authorization expired', 未连接:'Disconnected',
      已连接:'Connected', '连接中，离线时自动重试':'Connecting, retries automatically when offline',
      未启用中继:'Relay off', 中继在线:'Relay online', 中继连接中:'Connecting to relay',
      中继连接异常:'Relay unavailable',
      '中继连接已断开，正在重试':'Relay disconnected, retrying',
      '匹配码冲突，请换一个码':'Code already in use. Choose a new code.',
      '中继暂时不可用，正在重试':'Relay unavailable, retrying',
      '无法连接中继，请检查网络和服务状态，正在重试':'Cannot reach the relay. Check your network and service. Retrying',
      '原网络不可用，正在重试。可选择其他网络。':'Previous network unavailable. Retrying. You can choose another network.',
      '工作台已离开，请刷新或输入配对码':'This Hub is no longer available. Refresh or enter a pairing code.',
      '配对码与所选 Hub 或线路不符，请核对电脑和网络':'This code is for another Hub or network. Check the computer and network.',
      '请刷新页面，选择 Hub 后输入配对码':'Refresh the page, choose a Hub, then enter its pairing code.',
      '请先处理待确认的设备，或重新生成直连码':'Review pending requests or generate a new direct code.',
      '请先显示本机，确认个人 Tailscale 账号和直连可用后重试':'Show this Hub and check your personal Tailscale account and direct connection before trying again.',
      '无法核实同账号个人设备，请检查两端的 Tailscale，刷新后重试或改用配对码':'Could not verify both devices. Check Tailscale, refresh or use a pairing code.',
      '对方还未允许配对。请在目标电脑确认后重试，已拒绝时请取消并重新申请':'Allow pairing on the other computer first. If denied, cancel and request again.',
      '这台设备已经配对，请查看已保存的设备':'This device is already paired. Check saved devices.',
      '未完成旧版配对，请核对两端的配对状态和 Tailscale 连接，再刷新或改用配对码':'Pairing with the older Hub did not finish. Check Tailscale and both devices, then refresh or use a code.',
      '已有配对请求，请在电脑确认或取消':'Another pairing request is pending. Confirm or cancel it first.',
      '无法保存配对，请检查电脑的磁盘权限和可用空间后重试':'Could not save pairing. Check disk access and free space on the computer, then retry.',
      '请先更新两台电脑的小刺，再允许访问工作台':'Update Moki on both computers before granting workspace access.',
      '未找到可授权的电脑':'Could not find the paired computer.',
      '请使用 48 个字以内的单行名称':'Use a single line of up to 48 characters.',
      '网络已变化，请重新生成配对码。':'Network changed. Create a new code.',
    }
    return Object.prototype.hasOwnProperty.call(captions, status) ? captions[status] : workspaceError(status)?.en || status
  }
  let lastChecks = '', requestedAt = 0
  function connectionStatus(v, hub) {
    const checks = v.Checks || []
    const local = !hub && v.Active === 'local'
    const ready = checks.some(c => c.State !== 'idle' && c.State !== 'unconfigured')
    const at = Math.max(0, ...checks.map(c => c.CheckedAt || 0))
    if (at > requestedAt || Date.now() / 1000 - requestedAt > 12) requestedAt = 0
    el('checked').textContent = at ? ui('上次检测 ', 'Last checked ') + new Date(at * 1000).toLocaleTimeString(document.documentElement.lang, {hour12:false}) : ''
    el('probe').disabled = !ready || !!requestedAt
    el('probe').textContent = requestedAt ? ui('检测中…', 'Checking…') : ui('立即检测', 'Check now')
    el('pathTitle').textContent = hub ? ui('本机接入状态', 'Local connectivity') : ui('工作台连接状态', 'Workspace connection')
    const key = JSON.stringify([checks, local, english])
    if (key !== lastChecks) {
      lastChecks = key
      el('checks').replaceChildren(...Object.entries(names).map(([kind, name]) => {
        const item = make('div', '')
        const c = checks.find(c => c.Kind === kind)
        const good = c?.State === 'online'
        const bad = c?.State === 'offline' || c?.State === 'revoked'
        const state = c?.Active && good ? ui('使用中', 'In use') : statusLabel(states[c?.State]) || (local ? ui('无需连接', 'No connection needed') : statusLabel('未配置'))
        item.append(make('dt', statusLabel(name)), make('dd', state + (c?.LatencyMS ? ' · ' + c.LatencyMS + ' ms' : ''),
          good ? 'online' : bad ? 'warn' : 'away'))
        return item
      }))
    }
    const warning = checks.find(c => c.Note)?.Note
    // An existing phone may still know only the LAN address. It must learn
    // the second route over a working connection before leaving Wi-Fi.
    const needsPhoneCheck = hub && v.Auto && v.Peers?.some(p => p.Mobile && p.Path !== 'tailscale' && !p.Verified?.includes('tailscale')) &&
      ['lan', 'tailscale'].every(kind => checks.some(c => c.Kind === kind && c.State === 'online'))
    const noPhone = hub && v.Network && !v.Network.Code && !v.Peers?.some(p => p.Mobile) && !v.Requests?.some(q => q.Mobile)
    const hint = noPhone && v.Network.PersonalDirect
      ? ui('在同账号手机上选择这台电脑并确认配对，无需回到电脑。', 'Choose this computer on your phone and confirm pairing there. No need to return to this computer.')
      : noPhone && v.Network.TailVisible && v.Network.TailBeacon
      ? ui('同账号手机可选中这台电脑申请免输码配对。请在这里确认，也可生成配对码。', 'Select this computer on your phone to request pairing on the same Tailscale account. Confirm here, or generate a code.')
      : noPhone ? ui('这台电脑还没有配对手机。请在「连接新设备」生成配对码，用手机扫码或输码，再到电脑核对。', 'No phone is paired with this computer. Generate a code under Connect a new device, scan or enter it on your phone and confirm on this computer.')
      : needsPhoneCheck ? ui('电脑两条线路自测通过。先在同一 Wi-Fi 下打开「手机设置 → 连接状态」，点「立即检测」。Tailscale 显示「可用」后，可打开「本次优先用 Tailscale」或切到流量，复查是否为「使用中」。', 'Both connections work on this computer. First stay on the same Wi-Fi and tap Check now under Phone settings → Connection status. Once Tailscale is available, prefer it for this session or switch to mobile data and confirm it is in use.')
      : hub ? ui('这里显示电脑自测结果。要确认离开 Wi-Fi 后能否使用，请用手机流量在「手机设置 → 连接状态」点「立即检测」。', 'These checks run on your computer. To test remote access, switch to mobile data and tap Check now under Phone settings → Connection status.')
      : local ? ui('正在使用本机工作台，无需网络。加入其他工作台后会自动检测三条线路。', 'The local workspace needs no network. When you join another workspace, all three routes are checked automatically.')
      : v.Active === 'legacy' ? ui('当前使用原配置地址。通过配对码连接工作台后可自动切换线路。', 'Using the original configured address. Connect a workspace with a pairing code for automatic route selection.')
      : !checks.length ? ui('连接已配对的工作台后，会自动检测三条线路。', 'All three routes are checked automatically after you connect to a paired workspace.')
      : ui('优先使用局域网，其次是 Tailscale 和公网中继。连接正常时保留当前工作。', 'LAN is preferred, followed by Tailscale and the public relay. Work continues on the current connection while it is healthy.')
    const problem = statusLabel(warning) || (checks.some(c => c.State === 'offline') ? ui('请检查两端网络、Tailscale 登录和中继连接。后台会自动重试。', 'Check both networks, Tailscale sign-in and the relay. Retries run in the background.') : '')
    el('pathHint').textContent = checks.some(c => c.State === 'revoked') ? ui('授权已失效，请重新配对。', 'Authorization expired. Pair again.')
      : noPhone && problem ? problem + ' ' + hint : problem || hint
    if (hub && !v.Auto && !v.Network?.Code && tailAddress(v) && v.Peers?.some(p => p.Mobile) && checks.some(c => c.Kind === 'tailscale' && c.State === 'idle')) {
      el('pathHint').textContent = ui('电脑已连上 Tailscale，小刺还没启用这条线路。点「启用两种直连」，再让手机在同一 Wi-Fi 下点「立即检测」。无需重新配对。', 'Tailscale is connected but not enabled in Moki. Enable both connections, then tap Check now on your phone on the same Wi-Fi. No need to pair again.')
    }
    const canChoose = hub && v.Network?.Interfaces?.length && v.Peers?.length && !v.Network.Code
    el('enablePaths').hidden = !canChoose || v.Auto
    el('singlePath').hidden = !canChoose || !v.Auto
    el('showRelay').hidden = !hub || !!v.Address
    el('pathActions').hidden = el('enablePaths').hidden && el('showRelay').hidden
  }
  function drawQR() {
    if (currentQR) el('qr').src = 'data:image/png;base64,' + (showLegacy ? legacyQR : currentQR)
    else el('qr').removeAttribute('src')
    el('legacyQr').hidden = !legacyQR
    el('legacyQr').textContent = showLegacy ? ui('多线路二维码', 'Multi-network QR code') : ui('旧版二维码', 'Legacy QR code')
  }
  el('legacyQr').onclick = () => { showLegacy = !showLegacy; drawQR() }
  el('auto').onchange = () => { autoChanged = true }
  el('probe').onclick = () => update({Op:'check'})
  // Polls may change reachability. Keep the user's network choice and any
  // half-entered confirmation intact while a route is being checked.
  let across, share = '', ready = false, conflict = false
  function chooseNetwork(value) {
    across = value
    if (lastView?.Network) network(lastView)
  }
  el('same').onclick = () => chooseNetwork(false)
  el('across').onclick = () => chooseNetwork(true)
  function tailAddress(v) {
    const n = v?.Network
    return n?.Tailscale && n.Interfaces?.includes(n.Tailscale) ? n.Tailscale : ''
  }
  el('backLocal').onclick = () => {
    const tail = tailAddress(lastView)
    if (tail) el('network').value = tail
    chooseNetwork(false)
    el('generate').focus()
  }
  el('network').onchange = () => { if (lastView?.Network) network(lastView) }
  el('showRelay').onclick = () => {
    chooseNetwork(true)
    el('across').focus()
  }
  el('configure').onclick = () => {
    el('advanced').open = el('options').open = true
    el('server').focus()
  }
  el('useDefault').onclick = () => {
    if (!lastView?.DefaultRelay || lastView.Address) return
    update({Op:'relay', Address:lastView.DefaultRelay, UseDefault:true})
  }
  el('checkRelay').onclick = () => update({Op:'check'})
  el('enablePaths').onclick = () => update({Op:'paths', Address:boundHost || el('network').value})
  el('singlePath').onclick = () => confirm(ui('停止其他直连，正在使用这些线路的设备会断开。继续吗？', 'Stop other direct connections? Devices using them will disconnect.')) &&
    update({Op:'paths', Address:el('network').value, Single:true})

  function choice(v, direct, online, check) {
    const enabled = !!v.Address
    const offered = !!v.DefaultRelay
    const tail = tailAddress(v)
    const offline = enabled && !online && (check?.State === 'offline' || !['中继在线','中继连接中'].includes(v.Status))
    el('same').setAttribute('aria-pressed', !across)
    el('across').setAttribute('aria-pressed', across)
    el('localIntro').hidden = across
    el('directHint').textContent = tail && el('network').value === tail
      ? ui('已选 Tailscale。两端接入同一 Tailscale 网络后，即使不在同一 Wi-Fi 也可扫码或输入 12 位码。', 'On the same Tailscale network, scan the QR code or enter 12 characters even on different Wi-Fi networks.')
      : ui('选择这台电脑后，在这里生成局域网配对码。也可以直接扫码。', 'After selecting this computer, generate its LAN code here. You can also scan the QR code.')
    el('crossIntro').hidden = !across
    el('autoLabel').hidden = !direct
    el('showRelay').hidden = across || !!v.Network.Code
    el('pathActions').hidden = el('enablePaths').hidden && el('showRelay').hidden
    el('generate').hidden = across && !online
    el('generate').disabled = across ? !online : !direct
    const title = across ? ui('生成跨网邀请', 'Create remote invitation') : ui('生成配对码', 'Generate pairing code')
    if (el('generate').lastChild.textContent !== title) el('generate').lastChild.textContent = title
    el('useDefault').hidden = !across || enabled || !offered
    el('configure').hidden = !across || enabled
    el('configure').textContent = offered ? ui('改用自建中继', 'Use a different relay') : ui('使用自建中继', 'Use your own relay')
    el('stopRelay').hidden = !across || !enabled
    el('backLocal').hidden = !across || !direct || (enabled || offered) && !(tail && !online)
    el('backLocal').textContent = tail ? ui('改用 Tailscale 直连', 'Use Tailscale directly') : ui('改用同一网络', 'Use the same network')
    el('backLocal').classList.toggle('go', !enabled && !offered)
    el('checkRelay').hidden = !across || !offline
    el('checkRelay').disabled = !!requestedAt
    el('checkRelay').textContent = requestedAt ? ui('检测中…', 'Checking…') : ui('重新检测', 'Check again')
    if (!across) return
    const origin = v.Address || v.DefaultRelay
    el('origin').textContent = origin?.replace(/^https:\/\//, '') || ''
    const state = !enabled ? (offered ? ui('默认中继 · 未启用', 'Default relay · Off') : ui('此版本暂未提供默认中继', 'No default relay in this version'))
      : (v.Managed ? ui('默认中继', 'Default relay') : ui('自建中继', 'Self-hosted relay')) + (online ? ui(' · 可用', ' · Available') : offline ? ui(' · 连接异常', ' · Unavailable') : ui(' · 连接检测中', ' · Checking'))
    if (el('crossState').textContent !== state) el('crossState').textContent = state
    el('crossState').className = online ? 'online' : offline ? 'warn' : ''
    el('crossHint').textContent = !enabled ? (offered
      ? ui('启用后，出门也能连这台电脑。中继转发加密数据，可看到连接时间、IP 和流量。可随时停用。', 'Connect away from home. The relay forwards encrypted data and can see connection times, IP addresses and traffic volume. You can turn it off anytime.')
      : ui('可先连到同一 Wi-Fi 或 Tailscale。已有自建中继的用户只需在电脑配置一次，手机直接扫码。', 'Use the same Wi-Fi or Tailscale network. If you run a relay, set it up once on the computer and scan with your phone.'))
      : online ? ui('手机可用流量连接。扫码或粘贴邀请后，在这台电脑确认。', 'Mobile data works. Scan or paste the invitation, then confirm here.')
      : offline ? statusLabel(check?.Note || v.Status) + ui('。请检查网络和服务状态，连接恢复后会自动重试。', '. Check your network and the relay. Reconnection is automatic.')
      : ui('正在检查这台电脑能否通过中继接收连接。检测通过后可以生成邀请。', 'Checking if the relay can reach this computer. Create an invitation once the check passes.')
  }

  function network(v) {
    const n = v.Network
    el('networkPanel').hidden = el('netopts').hidden = !n
    if (!n) return
    const choices = n.Interfaces || []
    const select = el('network')
    const key = JSON.stringify([choices, n.Tailscale, english])
    const label = ip => (ip === n.Tailscale ? 'Tailscale' : ip.startsWith('100.') ? ui('共享地址，请核对 Tailscale', 'Shared address, check Tailscale') : ui('局域网', 'LAN')) + ' · ' + ip
    if (key !== select.dataset.list) {
      const selected = select.value || n.Host
      select.replaceChildren(...choices.map(ip => new Option(label(ip), ip)))
      select.dataset.list = key
      if (choices.includes(selected)) select.value = selected
    }
    boundHost = n.Host
    el('networkHint').textContent = choices.length > 1 ? ui(choices.length + ' 个可用网络', choices.length + ' networks available') : choices.length ? label(choices[0]) : statusLabel('未连接')
    const check = v.Checks?.find(c => c.Kind === 'relay')
    const online = !!v.Address && v.Status === '中继在线' && check?.State === 'online'
    if (n.Code) across = !!n.RelayOnly
    else if (across === undefined) across = !choices.length && !!(v.Address || v.DefaultRelay)
    choice(v, !!choices.length, online, check)
    el('problem').textContent = across ? statusLabel(n.InviteProblem) || '' : statusLabel(n.Problem) ||
      (!choices.length ? ui('未找到直连网络。请连上 Wi-Fi 或 Tailscale，或选择「跨网连接」。', 'No direct connection. Connect to Wi-Fi or Tailscale, or choose Remote access.') : '')
    el('refreshCode').disabled = across ? !online : !choices.length
    el('networkPanel').toggleAttribute('data-cross', across)
    el('before').hidden = !!n.Code
    el('invite').hidden = !n.Code
    el('discovery').hidden = across && !n.Beacon && !n.TailBeacon
    const marker = label => ui('小刺 ', 'Moki ') + label
    const labels = [n.Beacon && ui('局域网 · ', 'LAN · ') + marker(n.Beacon),
      n.TailBeacon && 'Tailscale · ' + marker(n.TailBeacon)].filter(Boolean)
    el('markers').textContent = labels.join(' / ')
    el('displayForm').hidden = el('displayHelp').hidden = n.Display === undefined
    if (el('display').dataset.saved !== n.Display && n.Display !== undefined) {
      el('display').dataset.saved = n.Display
      el('display').value = n.Display
    }
    el('marker').textContent = n.Hidden ? ui('本机已隐藏', 'This computer is hidden') :
      labels.length ? (n.Display || ui('本机可被发现', 'This computer is visible')) : ui('局域网暂不可见', 'Not visible on the LAN')
    el('discoveryState').textContent = n.Hidden ? ui('已配对设备仍可连接，也可扫码或输码。', 'Paired devices can still connect. Scanning and manual entry still work.')
      : n.DiscoveryFailed ? ui('部分网络公告失败。请检查网络，或直接扫码。', 'Some announcements failed. Check the network or scan instead.')
      : n.PersonalDirect ? ui('同账号 Tailscale 设备只需在连接端确认，无需回到这台电脑。', 'Confirm on your other Tailscale device. No need to return to this computer.')
      : n.TailBeacon && n.TailVisible ? ui('同账号 Tailscale 设备可申请免输码配对，首次需在这里确认。', 'Devices on your Tailscale account can request pairing. Confirm each new device here.')
      : labels.length && across ? ui('选了局域网或 Tailscale 标记？请回到「同一网络」生成 12 位码。', 'Selected a LAN or Tailscale label? Use Same network for a 12-character code.')
      : n.TailBeacon && select.value !== n.Tailscale ? ui('通过 Tailscale 配对时，先在「选择网络」选 Tailscale，再生成 12 位码。', 'To pair over Tailscale, choose Tailscale under Select network before generating the 12-character code.')
      : n.Beacon && n.Tailscale && select.value === n.Tailscale ? ui('当前选择了 Tailscale。要用局域网标记，请先在「选择网络」改选局域网，再生成码。', 'Tailscale is selected. For the LAN label, select LAN under Choose network before generating a code.')
      : labels.length ? ui('在另一台设备上选择这台电脑，输入它的 12 位码。可在详情里核对标记。', 'Choose this computer on the other device and enter its 12-character code. Check the label in Details.')
      : ui('请检查局域网直连，也可直接扫码或输码。', 'Check the LAN connection or use a QR code or a pairing code.')
    el('toggleDiscovery').textContent = n.Hidden ? ui('显示本机', 'Show this computer') : ui('隐藏本机', 'Hide this computer')
    if (n.Code !== invitation) {
      if (invitation && !n.Code && expires <= Date.now()) notice(message('配对码已过期，可以重新生成。', 'Pairing code expired. Generate a new one.'))
      showLegacy = false
      el('rawInvite').hidden = true
      el('rawInvite').value = ''
      invitation = n.Code || ''
    }
    ready = !across || (online && n.Ready && !!n.Share)
    const interrupted = across && !!n.Code && !online
    conflict = !interrupted && !!n.InviteProblem
    share = ready ? n.Share || '' : ''
    const phrase = ready ? invitation.match(across ? /.{1,3}/g : /.{1,4}/g)?.join(' ') || '' : ''
    if (el('phrase').textContent !== phrase) el('phrase').textContent = phrase
    if (!ready) {
      el('rawInvite').hidden = true
      el('rawInvite').value = ''
    }
    el('inviteTitle').textContent = !across ? ui('扫码或输入配对码', 'Scan or enter the pairing code') : ready ? ui('扫码或粘贴跨网邀请', 'Scan or paste the remote invitation')
      : interrupted ? ui('中继暂不可用，正在重连', 'Relay unavailable, reconnecting') : conflict ? ui('暂时无法生成邀请', 'Could not create an invitation') : ui('正在准备跨网邀请…', 'Preparing remote invitation…')
    el('inviteHint').textContent = !across ? ui('用 Android 或 iOS App 扫码，也可在手机或另一台电脑的「加入工作台」输入 12 位码直连。', 'Scan in the Android or iOS app, or enter the 12 characters on your phone or under Join a workspace on the other computer.')
      : interrupted ? ui('先别扫码。连接恢复后会重新显示有效邀请，也可以取消后改用同一网络。', 'Wait for the invitation to reappear before scanning, or cancel and use the same network.')
      : !ready ? (conflict ? ui('可以换一个码，或取消后检查中继。', 'Try a new code, or cancel and check the relay.') : ui('请保持工作台开启，等待中继就绪。', 'Keep the workspace open until the relay is ready.'))
      : ui('用小刺扫码或点「输入配对码或粘贴邀请」。另一台电脑在「加入工作台」粘贴。手机需 Android 版 0.5 或 iOS 版 0.3 及以上。', 'Scan or paste in Moki for Android 0.5+ or iOS 0.3+. On another computer, paste under Join a workspace. ') +
        (v.Managed ? ui('两端使用相同默认中继时，只需输入下方 9 位码。', 'On the same default relay, you only need the 9 digits below.') : ui('手输 9 位码时，还需填写 ' + v.Address + '。', 'To enter the 9 digits manually, also enter ' + v.Address + '.'))
    const qr = ready ? n.QR || '' : ''
    if (currentQR !== qr || legacyQR !== n.LegacyQR) {
      currentQR = qr
      legacyQR = n.LegacyQR
      if (!legacyQR) showLegacy = false
      drawQR()
    }
    expires = Date.parse(n.Until)
    countdown()
  }

  function remaining(until) {
    const seconds = Math.max(0, Math.ceil((until - Date.now()) / 1000))
    if (!seconds) return ''
    const minutes = Math.floor(seconds / 60)
    const rest = String(seconds % 60).padStart(2, '0')
    return ui(minutes + ' 分 ' + rest + ' 秒', minutes + ':' + rest)
  }
  function countdown() {
    for (const section of pending.values()) {
      const item = section.querySelector('.remaining')
      if (!item) continue
      const left = remaining(Date.parse(item.dataset.until))
      item.textContent = left ? ui('请在 ' + left + ' 内确认', 'Confirm within ' + left) : ui('请求已过期，请重新发起', 'Request expired. Try again.')
      section.querySelector('.go').disabled = !left
    }
    if (!invitation) return
    const left = remaining(expires)
    el('qr').hidden = el('phrase').parentElement.hidden = !left || !ready
    el('copyInvite').hidden = !share || !left
    if (!left) { el('rawInvite').hidden = true; el('rawInvite').value = '' }
    el('expires').textContent = left ? ui('仅限一台设备 · ' + left + '后失效', 'One device · Expires in ' + left) : ui('配对码已失效，请重新生成', 'Code expired. Generate a new one.')
  }
  const clock = setInterval(countdown, 1000)
  el('displayForm').onsubmit = e => {
    e.preventDefault()
    update({Op:'display', Display:el('display').value.trim()})
  }
  el('toggleDiscovery').onclick = () => update({ Op:lastView.Network.Hidden ? 'show-nearby' : 'hide-nearby' })
  el('generate').onclick = el('refreshCode').onclick = () => {
    if (across) return update({ Op:'invite', Relay:true })
    const Address = el('network').value
    if (boundHost && boundHost !== Address && !confirm(ui('更换网络会断开已连接的设备，继续吗？', 'Changing networks disconnects existing devices. Continue?'))) return
    update({ Op:'invite', Address, Single:!el('auto').checked })
  }
  el('cancelCode').onclick = () => update({ Op:'cancel-invite' })
  el('copyInvite').onclick = async () => {
    if (!share || expires <= Date.now()) return
    const raw = share
    try {
      await navigator.clipboard.writeText(raw)
      if (share === raw) notice(message('邀请已复制。请只粘贴到自己的设备，回到这里核对数字。', 'Invitation copied. Paste only on your device, then verify the digits here.'))
    } catch {
      if (share !== raw || expires <= Date.now()) return
      const field = el('rawInvite')
      field.value = raw
      field.hidden = false
      field.focus()
      field.select()
      notice(message('浏览器没有允许复制。请手动复制选中的完整邀请。', 'Clipboard access denied. Copy the full selected invitation manually.'))
    }
  }
  el('copyCode').onclick = async () => {
    if (!invitation || !ready || expires <= Date.now()) return
    try {
      await navigator.clipboard.writeText(invitation)
      notice(across ? message('已复制 9 位码。需要连同地址一起复制时，请点「复制邀请」。', '9 digits copied. To include the address, select Copy invitation.') : message('配对码已复制，只分享给你要连接的设备。', 'Code copied. Share only with the device you want to connect.'))
    } catch {
      const range = document.createRange()
      range.selectNodeContents(el('phrase'))
      const selection = getSelection()
      selection.removeAllRanges()
      selection.addRange(range)
      notice(message('请手动复制选中的配对码。', 'Copy the selected pairing code manually.'))
    }
  }
  let selectedHub = null, previousEntry = '', usePersonal = false
  const noteKey = r => 'moki.hub-note.' + (r.Device ? r.Device + '.' + r.Address.split(':').pop() : r.Pin || r.ID)
  function hubTitle(r) {
    return stored(noteKey(r)) || r.Display || r.Machine || ui('电脑 ', 'Computer ') + r.Address.replace('https://', '')
  }
  const isSelected = row => row.ID === selectedHub?.ID && row.Address === selectedHub?.Address
  function selectHub(row, manual = false) {
    if (!selectedHub) previousEntry = el('digits').value
    if (row !== selectedHub) el('personalGrant').checked = true
    selectedHub = row
    usePersonal = !!(row && !manual && personalMethod(row))
    el('digits').value = row ? '' : previousEntry
    nodeHint()
    el(usePersonal ? 'personalSubmit' : 'digits').focus()
  }
  el('unselect').onclick = () => selectHub(null)
  el('useCode').onclick = () => selectHub(selectedHub, true)
  function stillPersonal() {
    return lastView?.Nearby?.some(r => samePersonalHub(r, selectedHub))
  }
  function personalDesktop() {
    return lastView?.Embedded && lastView.WorkbenchCapable && selectedHub?.Method === 'personal'
  }
  el('personalGrant').onchange = nodeHint
  el('personalSubmit').onclick = () => {
    if (busy || !usePersonal || !stillPersonal()) return nodeHint()
    const {ID, Address, Device, Method, Pin} = selectedHub
    const join = personalDesktop() && el('personalGrant').checked
    update({Op:Method, ID, Target:Address, Device, Pin, ...(join ? {Workbench:true} : {})}, join)
  }
  function nodeHint() {
    el('selection').hidden = !selectedHub
    el('personalChoice').hidden = !selectedHub || !usePersonal
    el('nearby').hidden = !el('personalChoice').hidden
    el('digits').placeholder = selectedHub ? ui('12 位直连码', '12-character code') :
      ui('12 位直连码、9 位匹配码或跨网邀请', '12-character code, 9 digits or invitation')
    if (selectedHub) {
      el('selectedHub').textContent = ui('连接 ', 'Connect to ') + hubTitle(selectedHub) + ' · ' + statusLabel(names[selectedHub.Path])
      if (usePersonal) {
        const ready = stillPersonal()
        const desktop = personalDesktop()
        const join = desktop && el('personalGrant').checked
        el('personalSubmit').disabled = !ready
        el('personalDesktop').hidden = !desktop
        el('personalRights').textContent = join ? ui(...desktopAccess) + ' ' + ui(...joinScope) :
          ui('仅保存配对。之后可以选择只接任务，或请对方在「已配对设备」中允许工作台访问。', 'Only save pairing. Later you can receive tasks only or grant workspace access under Paired devices on the other computer.')
        el('personalSubmit').textContent = join ? ui('确认并加入', 'Confirm and join')
          : desktop ? ui('只保存配对', 'Save pairing only') : ui('确认连接', 'Confirm connection')
        el('personalScope').textContent = (selectedHub.Machine ? selectedHub.Machine + ' · ' : '') + (selectedHub.Method === 'personal-legacy'
          ? ui('使用已信任的 SSH 连接核对两台电脑并保存配对。旧版只能接任务，请更新后再加入工作台。', 'Verify and pair over your trusted SSH connection. The older version only supports tasks. Update it to join the workspace.')
          : ui('两台电脑使用同一个 Tailscale 个人账号。只确认你自己的设备。', 'Both computers use the same personal Tailscale account. Confirm only your own devices.'))
        el('nodeHint').textContent = ready ? '' : ui('设备或身份已变化，请重新选择。', 'Device or identity changed. Choose again.')
        return
      }
      el('nodeHint').textContent = lastView?.Nearby?.some(isSelected)
        ? ui('请输入所选电脑的 12 位直连码。', 'Enter the 12-character code on the selected computer.')
        : ui('所选电脑已离线。请刷新列表或重新选择。', 'This computer went offline. Refresh or choose another Hub.')
      return
    }
    const value = el('digits').value.trim()
    const short = /^\d{9}$/.test(value.replace(/[- ]/g, ''))
    el('nodeHint').textContent = short ? (lastView?.DefaultRelay ? ui('默认中继 · ', 'Default relay · ') + lastView.DefaultRelay : ui('请粘贴完整跨网邀请，或展开下方选项填写中继地址。', 'Paste the full remote invitation or expand the options below to enter the relay address.')) :
      value.startsWith('life-agent:pair:3:') ? ui('跨网邀请包含中继地址。请只使用自己的电脑生成的邀请。', 'The invitation includes a relay address. Use only invitations from your own computer.') : ''
  }
  el('digits').oninput = nodeHint
  el('nearby').onsubmit = e => {
    e.preventDefault()
    if (usePersonal && selectedHub) return
    const code = el('digits').value.trim()
    if (selectedHub) {
      if (!lastView?.Nearby?.some(isSelected)) return nodeHint()
      if (!matchesNearbyCode(code, selectedHub.Address)) {
        notice(message('请输入所选电脑和线路对应的 12 位直连码。', 'Enter the 12-character code for the selected computer and network.'), true)
        return
      }
      return update({Op:'pair', ID:selectedHub.ID, Target:selectedHub.Address, Code:code})
    }
    const short = code.replace(/[- ]/g, '')
    if (/^\d{9}$/.test(short) && !lastView?.DefaultRelay) {
      el('advancedNode').open = true
      mode(true)
      el('legacydigits').value = short
      el('address').focus()
      return
    }
    update({ Op:'pair', Code:code })
  }
  let relay
  const addresses = { relay:stored('relay'), direct:stored('direct') }
  function mode(value) {
    if (relay !== undefined) addresses[relay ? 'relay' : 'direct'] = el('address').value
    relay = value
    el('direct').setAttribute('aria-pressed', !relay)
    el('relay').setAttribute('aria-pressed', relay)
    el('addressLabel').textContent = relay ? ui('中继地址', 'Relay address') : ui('工作台地址', 'Workspace address')
    el('address').placeholder = relay ? 'https://relay.example.org' : 'https://home.example.ts.net'
    el('address').value = addresses[relay ? 'relay' : 'direct']
  }
  el('direct').onclick = () => mode(false)
  el('relay').onclick = () => mode(true)
  el('rotate').onclick = () => confirm(ui('更换后旧码和未确认的请求失效，已配对设备保留。', 'Replacing the code invalidates the old code and pending requests. Paired devices are kept.')) && update({ Op:'rotate' })
  el('stopRelay').onclick = el('disable').onclick = () => confirm(ui('停用会断开所有中继连接并清除中继配置。只通过中继连接的设备将离线。仍要停用吗？', 'Turning off the relay disconnects all relay sessions and removes the relay settings. Devices without another route will go offline. Turn it off?')) && update({ Op:'relay' })
  el('setup').onsubmit = e => {
    e.preventDefault()
    if (!el('disable').hidden && !confirm(ui('保存会重连中继，请确认当前没有任务执行。', 'Saving reconnects the relay. Make sure no tasks are running before continuing.'))) return
    update({ Op:'relay', Address:el('server').value, Secret:el('secret').value, EnablePaths:!el('relayPrivate').hidden && el('alsoPrivate').checked })
  }
  el('pair').onsubmit = e => {
    e.preventDefault()
    update({ Op:'pair', Address:el('address').value, Relay:relay, Code:el('legacydigits').value })
  }

  function requestForm(q, hub) {
    const section = make('section', '')
    section.dataset.request = q.Key
    const form = make('form', '')
    const join = !hub && lastView.Embedded && lastView.WorkbenchCapable
    const access = hub && !q.Mobile && q.WorkbenchCapable ? make('input', '') : null
    const grant = () => access ? {Workbench:access.checked} : {}
    function computerAccess() {
      if (q.Mobile) return
      if (join) {
        section.append(make('p', caption(...joinScope)))
        return
      }
      if (!hub) return
      if (!access) {
        section.append(make('p', caption('这台电脑目前只能接任务。要查看会话，请先更新并重启两端的小刺，再到「已配对设备」允许访问工作台。',
          'This computer can only receive tasks. For sessions, update and restart Moki on both computers, then grant workspace access under Paired devices.')))
        return
      }
      const box = make('div', '', 'desktop-grant')
      access.type = 'checkbox'
      access.checked = true
      const label = make('label', '', 'grant')
      label.append(access, caption('允许这台电脑访问工作台', 'Allow this computer to access the workspace'))
      box.append(label, make('small', caption(...desktopAccess)),
        make('small', caption('取消勾选后，这台电脑只能接任务。', 'Clear this box to allow tasks only.')))
      section.append(box)
    }
    const device = q.Personal || q.Name
    section.append(make('h2', caption(`与 ${device} 配对`, `Pair with ${device}`)))
    if (q.Until) {
      const time = make('small', '', 'remaining')
      time.dataset.until = q.Until
      time.setAttribute('aria-live', 'off')
      section.append(time)
    }
    if (q.Personal) {
      section.append(make('p', hub
        ? (q.Mobile
          ? caption('同账号 Tailscale 手机。允许后可查看消息和会话、派发任务并审批，不含管理权限。只允许你刚发起的申请。', 'Phone on your Tailscale account. Can view messages and sessions, assign tasks and approve actions. No management access. Allow only requests you initiated.')
          : caption('同账号 Tailscale 电脑。允许后，对方可以接收这个工作台的任务。只允许你刚发起的申请。', 'Computer on your Tailscale account. It can receive tasks from this workspace. Allow only requests you initiated.'))
        : caption('请先在对方电脑的「设备配对」点「允许配对」，再回来确认。', 'Allow pairing under Pair devices on the other computer, then confirm here.')))
      if (hub) section.append(make('small', (q.Platform || 'Node') + ' · ' + q.Name + ' · ' + q.ID.slice(0,10)))
      computerAccess()
      const actions = make('div', '', 'actions')
      actions.append(button(hub ? caption('允许配对', 'Allow pairing') : join ? caption('确认并加入', 'Confirm and join') : caption('确认并保存', 'Confirm and save'),
        () => update({Op:hub ? 'approve-personal' : 'confirm-personal', ID:q.Key, ...grant()}, join), 'go'))
      if (join) actions.append(button(caption('只保存配对', 'Save pairing only'), () => update({Op:'confirm-personal', ID:q.Key})))
      actions.append(button(caption('取消', 'Cancel'), () => update({Op:'deny', ID:q.Key})))
      section.append(actions)
      return section
    }
    const manage = make('input', '')
    manage.type = 'checkbox'
    if (q.Mobile) {
      const platform = q.Platform ? q.Platform + ' · ' : ''
      const path = names[q.Path] || ''
      const route = {lan:'LAN', tailscale:'Tailscale', relay:'Public relay'}[q.Path] || ''
      section.append(make('p', caption(
        platform + (path && path + '。') + '只确认你手中的手机。配对后，它可以查看消息和会话、派发任务并审批。',
        platform + (route && route + '. ') + 'Confirm only the phone in your hand. Once paired, it can view messages and sessions, assign tasks and approve actions.')))
      const grant = make('label', '', 'grant')
      grant.append(manage, caption('额外允许浏览电脑磁盘、添加项目和管理工作台设置、消息渠道、文件发送及交付配置', 'Also allow browsing computer disks, adding projects and managing workspace settings, channels, file sending and delivery configuration'))
      form.append(grant)
    } else {
      section.append(make('small', caption('请在对方电脑上输入这 6 位数字。只允许你发起的配对。', 'Enter these 6 digits on the other computer. Only allow pairings you started.')), make('strong', q.Verify))
      computerAccess()
    }
    const label = make('label', q.Mobile ? caption('输入手机显示的 8 位确认数字', 'Enter the 8 digits on your phone') : caption('输入对方电脑显示的 6 位数字', 'Enter the 6 digits on the other computer'))
    const input = make('input', '')
    input.required = true
    input.inputMode = 'numeric'
    input.maxLength = q.Mobile ? 10 : 8
    input.pattern = q.Mobile ? '[0-9]{8}' : '[0-9]{6}'
    input.oninput = () => { input.value = input.value.replace(/\s+/g, '') }
    input.autocomplete = 'off'
    label.append(input)
    const actions = make('div', '', 'actions')
    actions.append(make('button', hub ? caption('允许配对', 'Allow pairing') : join ? caption('确认并加入', 'Confirm and join') : caption('确认并保存', 'Confirm and save'), 'go'))
    const saveOnly = make('button', caption('只保存配对', 'Save pairing only'))
    if (join) actions.append(saveOnly)
    actions.append(button(caption('取消', 'Cancel'), () => update({ Op:'deny', ID:q.Key })))
    form.append(label, actions)
    form.onsubmit = e => {
      e.preventDefault()
      update({ Op:hub ? 'approve' : 'confirm', ID:q.Key, Code:input.value, Manage:manage.checked, ...grant() }, join && e.submitter !== saveOnly)
    }
    section.append(form)
    if (!hub) section.append(make('small', caption('请先在对方电脑点「允许配对」，再回这里确认并保存。', 'Select Allow pairing on the other computer first, then return here to confirm and save.')))
    return section
  }

  // A phone going online must not reset a confirmation that's being typed.
  const pending = new Map()
  function requests(items, hub) {
    for (const [key, section] of pending) {
      if (!items.some(q => q.Key === key)) {
        for (const node of labels.keys()) if (section.contains(node)) labels.delete(node)
        section.remove()
        pending.delete(key)
      }
    }
    for (const q of items) {
      if (pending.has(q.Key)) continue
      const section = requestForm(q, hub)
      pending.set(q.Key, section)
      el('requests').append(section)
      // When scanning on a short screen, scroll anchoring can leave the
      // confirmation above the code. Never move someone typing another one.
      if (hub && ((!root.activeElement || root.activeElement === document.body) || el('networkPanel').contains(root.activeElement))) {
        section.scrollIntoView({block:'nearest'})
      }
    }
  }
  // Only a confirmed pairing can associate a local note with a saved ID.
  // An address alone never renames a Hub already in the trust store.
  let noteRequest = null
  function rememberNote(a, v, savedPersonal) {
    if (a.Op === 'forget') {
      try { localStorage.removeItem(savedKey(a.ID)) } catch { /* optional */ }
      return
    }
    if (a.Op === 'deny') noteRequest = null
    let row
    if (['personal', 'personal-legacy', 'pair'].includes(a.Op)) {
      noteRequest = null
      if (!selectedHub || a.ID !== selectedHub.ID || a.Target !== selectedHub.Address) return
      if (a.Op !== 'personal-legacy' && !savedPersonal) {
        const requests = v.Requests?.filter(p => p.Address === a.Target)
        if (requests?.length === 1) noteRequest = {request:requests[0], row:selectedHub}
        return
      }
      row = selectedHub
    } else if (['confirm', 'confirm-personal'].includes(a.Op) && noteRequest && noteRequest.request.Key === a.ID) {
      row = noteRequest.row
    } else return
    const added = v.Peers?.filter(p => p.ID && (!v.SavedPeerID || p.ID === v.SavedPeerID) && !lastView.Peers?.some(old => old.ID === p.ID) &&
      (noteRequest ? p.ID === noteRequest.request.ID : p.Address === row.Address || p.Routes?.Tailscale === row.Address))
    noteRequest = null
    if (added?.length !== 1) return
    const key = noteKey(row)
    try {
      if (stored(key) || row.Device || row.Pin) localStorage.setItem(savedKey(added[0].ID), JSON.stringify({key}))
    } catch { /* Pairing remains available without local storage. */ }
  }
  function sourceName(p) {
    return p.ID === 'local' ? ui('本机', 'This computer') : savedTitle(p, stored)
  }
  function peerRow(p, v, hub) {
    const row = make('div', '', 'line row')
    const left = make('div', '', 'peer')
    const details = make('div', '')
    const active = v.Active === p.ID
    const saved = p.ID !== 'legacy' && p.ID !== 'local'
    const workspace = !hub && saved && v.Embedded && v.WorkbenchCapable
    const identity = (hub ? (p.Mobile ? ui('配对标识 ', 'Pairing ID ') : ui('电脑标识 ', 'Computer ID ')) : ui('工作台标识 ', 'Workspace ID ')) + p.ID.slice(0, 10)
    const device = pairedDevice(p)
    const registration = device.registration ? ui('注册名 ', 'Registered as ') + device.registration : ''
    const title = hub ? device.title : sourceName(p)
    const duplicate = !hub && v.Peers.some(other => other.ID !== p.ID && sourceName(other) === title)
    const target = saved ? device.title + ui('（', ' (') +
      [registration, identity].filter(Boolean).join(' · ') + ui('）', ')') : p.Name
    function chooseWorkspace(tasksOnly) {
      const action = desktopSwitch(v, p.ID, tasksOnly)
      // A click on the current workspace does not change the task source.
      if (active && !v.TasksOnly && !tasksOnly) return update(action)
      const question = tasksOnly
        ? ui('只为「' + title + '」接任务？本机仍默认打开自己的工作台。', 'Receive tasks only from ' + title + '? The default page will stay local.')
        : ui('加入「' + title + '」？', 'Join ' + title + '?')
      const scope = tasksOnly
        ? ui('对方可使用已共享的会话，默认可浏览本机个人文件夹和磁盘、创建项目并启用项目工具。', 'It can use shared sessions and, by default, browse your home folder and disks, create projects and enable project tools.')
        : ui(...joinScope)
      if (confirm(question + '\n' + target + '\n' + scope)) update(action)
    }
    details.append(make('b', title))
    if (workspace && active) details.append(make('small', v.TasksOnly ? ui('只接任务', 'Tasks only') : ui('默认工作台', 'Default workspace')))
    if (duplicate) details.append(make('small', identity))
    const meta = make('div', '', 'meta')
    if (hub) meta.append(make('span', p.Online ? ui('在线', 'Online') : ui('离线', 'Offline'), p.Online ? 'online' : 'away'))
    if (registration) meta.append(make('span', registration))
    if (saved) {
      if (!hub && p.Address) meta.append(make('span', p.Address))
      const kind = p.Mobile ? p.Platform || ui('手机', 'Phone') : hub ? ui('电脑', 'Computer') : ui('工作台', 'Workspace')
      if (hub && p.Online && names[p.Path]) meta.append(make('span', statusLabel(names[p.Path])))
      if (hub && !p.Mobile) meta.append(make('span', p.Workbench
        ? ui('可访问和管理工作台', 'Workspace access and management') : ui('只接任务', 'Tasks only')))
      meta.append(make('span', p.Mobile ? kind + ' · ' + identity : identity))
    } else if (p.ID === 'local') meta.append(make('span', ui('由这台电脑管理任务和会话', 'This computer manages tasks and sessions')))
    if (hub && p.Verified?.length) {
      const ways = p.Verified.map(k => statusLabel(names[k])).join(' · ')
      meta.append(make('span', ui('近 55 秒手机已连通 ', 'Reached by phone in the past 55s · ') + ways))
    }
    if (hub) details.append(meta)
    else if (saved) {
      const more = make('details', '', 'source-detail')
      more.append(make('summary', workspace ? ui('高级与详情', 'Advanced and details') : ui('详情', 'Details')))
      if (title !== device.title) more.append(make('small', device.title))
      more.append(meta)
      const extra = make('div', '', 'actions')
      if (workspace && !(active && v.TasksOnly)) extra.append(button(ui('只接任务', 'Tasks only'), () => chooseWorkspace(true)))
      if (!active) extra.append(button(ui('移除', 'Remove'), () => confirm(ui(`从本机移除 ${target}？`, `Remove ${target} from this computer?`)) &&
        update({ Op:'forget', ID:p.ID }), 'warn'))
      if (extra.childElementCount) more.append(extra)
      details.append(more)
    }
    left.append(icon(p.Mobile ? 'mobile' : 'laptop'), details)
    const actions = make('div', '', 'actions')
    if (hub && p.Mobile) {
      const label = p.Manage ? ui('关闭管理权限', 'Remove management access') : ui('允许管理', 'Allow management')
      actions.append(button(label, () => confirm(ui(`为 ${target} ${label}？管理权限包括浏览电脑磁盘、添加项目、工作台设置、消息渠道、文件发送和交付配置。`,
        `${label} for ${target}? This includes browsing computer disks, adding projects, workspace settings, channels, sending files and delivery configuration.`)) &&
        update({ Op:'manage', ID:p.ID, Manage:!p.Manage })))
    }
    if (hub && !p.Mobile) {
      const label = p.Workbench ? ui('关闭工作台访问', 'Remove workspace access') : ui('允许访问工作台', 'Allow workspace access')
      const scope = p.Workbench
        ? ui('这台电脑仍可接任务。要一起断开，请选「撤销授权」。', 'This computer will still receive tasks. Choose Revoke access to disconnect it as well.')
        : ui(...desktopAccess) + (p.WorkbenchCapable ? '' : ui(' 旧版电脑需要更新并完整重启后才能使用。', ' Update and restart Moki on older computers first.'))
      const toggle = button(label, () => {
        if (confirm(label + '\n' + target + '\n' + scope)) update({Op:'workbench', ID:p.ID, Workbench:!p.Workbench})
      })
      toggle.setAttribute('aria-label', label + ' · ' + target)
      actions.append(toggle)
    }
    if (hub) {
      const revoke = button(ui('撤销授权', 'Revoke access'), () => confirm(ui(`撤销 ${target} 的授权并断开连接？再次配对需在这里允许。`,
        `Revoke access and disconnect ${target}? Pairing again requires approval here.`)) &&
        update({ Op:'revoke', ID:p.ID }), 'warn')
      revoke.setAttribute('aria-label', revoke.textContent + ' · ' + target)
      actions.append(revoke)
    } else if (workspace) {
      const join = button(active && !v.TasksOnly ? ui('打开工作台', 'Open workspace') : ui('加入工作台', 'Join workspace'),
        () => chooseWorkspace(false), 'go')
      join.setAttribute('aria-label', join.textContent + ' ' + title + (duplicate ? ' · ' + identity : ''))
      actions.append(join)
    } else if (active) {
      actions.append(make('span', ui('当前', 'Current'), 'status'))
      if (!v.Embedded) actions.append(button(ui('断开', 'Disconnect'), () => update({ Op:'switch', ID:'off' })))
    } else {
      const current = v.Peers.find(other => other.ID === v.Active)
      const stop = current ? ui(`将停止为「${sourceName(current)}」接任务。\n`, `Stop receiving tasks from ${sourceName(current)}.\n`) : ''
      const local = p.ID === 'local'
      const question = local ? ui('切回本机接任务？', 'Receive tasks locally again?') :
        ui(`切换到「${title}」？\n${target} 可使用本机已共享的会话，默认可浏览个人文件夹和磁盘、创建或选择项目并启用项目工具。`,
           `Switch to ${title}?\n${target} can use shared sessions and, by default, browse your home folder and disks, create or select projects and enable project tools.`)
      const choose = button(local ? ui('切回本机', 'Switch back') : ui('切换', 'Switch'), () =>
        confirm(stop + question) && update({ Op:'switch', ID:p.ID }), 'go')
      choose.setAttribute('aria-label', local ? choose.textContent : choose.textContent + ' ' + title)
      actions.append(choose)
    }
    row.append(left, actions)
    return row
  }

  let foundKey = '', searchStarted = Date.now()
  function nearbyHubs(v) {
    const rows = v.Nearby || []
    const waiting = Date.now() - searchStarted < 5000
    el('findTailHelp').hidden = waiting || rows.some(row => row.Path === 'tailscale')
    const key = JSON.stringify([english, rows, waiting && !rows.length, v.Peers?.map(p => [p.ID,p.Address,p.Routes]), v.Active])
    if (foundKey === key) return
    foundKey = key
    const found = el('found')
    found.replaceChildren()
    if (!rows.length) found.append(make('small', waiting ? ui('正在查找可加入的工作台…', 'Looking for workspaces…') :
      ui('暂未发现可加入的工作台', 'No workspaces found yet')))
    for (const row of rows) {
      const name = hubTitle(row)
      const route = statusLabel(names[row.Path])
      const saved = (v.Peers || []).find(p => p.ID !== 'local' && p.ID !== 'legacy' &&
        (p.Address === row.Address || p.Routes?.[row.Path === 'lan' ? 'LAN' : 'Tailscale'] === row.Address))
      const line = make('div', '', 'row discoveryRow')
      const left = make('div', '', 'peer')
      const info = make('div', '')
      const meta = make('div', '', 'meta')
      meta.append(make('span', ui('在线', 'Online'), 'online'), make('span', route))
      if (row.Device) meta.append(make('span', ui('我的设备', 'My device')))
      if (saved) meta.append(make('span', ui('已保存该地址', 'Saved address')))
      else if (personalMethod(row)) meta.append(make('span', ui('免输码', 'No code'), 'status'))
      if (rows.some(r => r !== row && hubTitle(r) === name)) meta.append(make('span', row.Address.replace('https://','')))
      const detail = make('details', '')
      detail.append(make('summary', ui('详情与备注', 'Details and note')),
        make('small', [row.Display, row.Display !== row.Machine && row.Machine, row.Address.replace('https://',''), ui('标记 ', 'Label ') + row.Label].filter(Boolean).join(' · ')))
      const edit = make('form', '', 'noteForm')
      const label = make('label', ui('本机备注', 'Local nickname'))
      const input = make('input', '')
      input.maxLength = 48
      input.value = stored(noteKey(row))
      input.placeholder = row.Display || ui('例如，书房电脑', 'e.g. Study computer')
      label.append(input)
      edit.append(label, make('button', ui('保存', 'Save')))
      edit.onsubmit = e => {
        e.preventDefault()
        const value = input.value.trim()
        if (/[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]/u.test(value)) return notice(ui('请使用单行备注。', 'Use a single line.'), true)
        try {
          if (value) localStorage.setItem(noteKey(row), value)
          else localStorage.removeItem(noteKey(row))
          previous = foundKey = ''
          paint(lastView)
          notice(message('本机备注已更新。', 'Local nickname updated.'))
        } catch { notice(ui('无法保存备注，请允许浏览器使用本机存储。', 'Allow local storage to save nicknames.'), true) }
      }
      detail.append(edit)
      if (!row.Device && !row.Pin) detail.append(make('small', ui('此设备只有临时标记。标记改变后请重新备注。', 'This note lasts until the discovery label changes.')))
      if (saved) detail.append(button(ui('重新配对', 'Pair again'), () => selectHub(row)))
      info.append(make('b', name), meta, detail)
      left.append(icon('laptop'), info)
      const join = button(saved ? ui('查看已保存', 'View saved') : personalMethod(row) ? ui('连接', 'Connect') : ui('配对', 'Pair'), () => {
        if (!saved) return selectHub(row)
        const item = Array.from(el('list').children).find(x => x.dataset.id === saved.ID)
        if (item) { item.tabIndex = -1; item.focus(); item.scrollIntoView({block:'nearest'}) }
      }, 'go')
      join.setAttribute('aria-label', join.textContent + ' ' + name + ' ' + route)
      line.append(left, join)
      found.append(line)
    }
  }
  el('rescan').onclick = () => {
    searchStarted = Date.now()
    update({Op:'rescan'})
  }
  let previous = '', initialized = false
  function paint(v) {
    lastView = v
    const hub = v.Role === 'hub'
    const desktop = !hub && v.Embedded && v.WorkbenchCapable
    el('loading').hidden = true
    el('content').hidden = el('computer').hidden = false
    el('tabs').hidden = !v.Embedded
    el(hub ? 'host-tab' : 'node-tab').setAttribute('aria-current', 'page')
    el('title').textContent = v.Embedded || hub ? ui('设备配对', 'Pair devices') : ui('本机接任务', 'Receive tasks')
    if (standalone) document.title = (hub ? ui('设备配对', 'Pair devices') : desktop ? ui('加入工作台', 'Join a workspace') : ui('本机接任务', 'Receive tasks')) + ui(' · 小刺', ' · Moki')
    el('name').textContent = v.Name
    el('identity').textContent = (hub ? ui('工作台标识 ', 'Workspace ID ') : ui('电脑标识 ', 'Computer ID ')) + v.ShortID
    el('status').textContent = hub ? ui('本机', 'This computer') : statusLabel(v.Status)
    el('status').toggleAttribute('data-online', !hub && v.Status === '已连接')
    el('node').hidden = el('nodeOptions').hidden = hub
    el('sourceHint').hidden = hub || !!desktop
    el('workspaceHint').hidden = !desktop
    el('oldComputer').hidden = hub || !v.Embedded || !!desktop
    el('hub').hidden = !hub
    connectionStatus(v, hub)
    if (hub && !autoChanged) el('auto').checked = v.Auto || !v.Network?.Host
    network(v)
    if (hub) {
      const status = el('relay-status')
      if (status.textContent !== statusLabel(v.Status)) status.textContent = statusLabel(v.Status)
      const online = v.Status === '中继在线'
      const error = v.Address && !online && v.Status !== '中继连接中'
      status.className = online ? 'status' : error ? 'warn' : ''
      el('relayHint').textContent = v.Address ? (error ? ui('中继连接异常', 'Relay unavailable') : statusLabel(v.Status)) : ui('Tailscale 与自建中继', 'Tailscale and self-hosted relay')
      el('relayHint').classList.toggle('warn', !!error)
      el('code').textContent = v.Code.replace(/(\d{3})(?=\d)/g, '$1 ')
      el('codeHint').textContent = !v.Address || v.Managed
        ? ui('此码仅用于另一台电脑通过 Tailscale Serve 连接。手机请使用上方的限时邀请。', 'This code is only for another computer using Tailscale Serve. Use the temporary invitation above for a phone.')
        : online ? ui('兼容已有自建中继。手机 App 或另一台电脑可输入这 9 位数字和下方中继地址。新设备建议使用上方的限时邀请。', 'For existing self-hosted relays, enter these 9 digits and the relay address on your other device. Use the temporary invitation above for new devices.')
        : ui('请等中继在线后再用这 9 位数字。已有局域网或 Tailscale 时，可直接扫码或输入 12 位码。', 'Wait until the relay is online before using these 9 digits. On LAN or Tailscale, scan or enter 12 characters.')
      el('current').textContent = v.Address || (v.DefaultRelay ? ui('可以在上方「跨网连接」启用默认中继。', 'Enable the default relay under Remote access above.') : ui('已有服务时，可在此设置自建中继。', 'Set up your own relay here if you have one.'))
      el('disable').hidden = !v.Address
      el('relayPrivate').hidden = !v.Network || v.Auto || !!v.Network.Host
    }
    if (!initialized) {
      el('server').value = v.Managed ? '' : v.Address
      if (!hub) {
        el('content').insertBefore(el('peers'), el('node'))
        el('addSource').append(el('nodeOptions'))
        el('sourceInfo').append(el('identity'), el('paths'))
        el('addSource').ontoggle = () => {
          if (el('addSource').open) { searchStarted = Date.now(); update() }
        }
        if (desktop && !v.Peers?.some(p => p.ID !== 'local' && p.ID !== 'legacy')) el('addSource').open = true
        mode(stored('last') === 'relay')
      }
      initialized = true
    }
    if (!hub) { nodeHint(); nearbyHubs(v) }
    requests(v.Requests || [], hub)
    countdown()
    const peers = [...(v.Peers || [])].sort((a, b) => {
      if (!hub && (a.ID === v.Active || b.ID === v.Active)) return Number(b.ID === v.Active) - Number(a.ID === v.Active)
      return a.ID.localeCompare(b.ID)
    })
    const key = JSON.stringify([peers, v.Active, v.TasksOnly, desktop, english])
    if (key === previous) return
    previous = key
    el('heading').textContent = hub ? ui('已配对设备', 'Paired devices') : desktop ? ui('这台电脑的工作台', 'Workspace on this computer')
      : ui('这台电脑为谁接任务？', 'Where should this computer receive tasks from?')
    const connected = peers.filter(p => p.Online).length
    el('count').textContent = hub && peers.length
      ? ui(`${connected} 台在线 · 共 ${peers.length} 台`, `${connected} of ${peers.length} online`) : ''
    const list = el('list')
    const focus = root.activeElement
    const focusedPeer = focus?.closest('#list .line')?.dataset.id
    list.replaceChildren()
    if (!peers.length) {
      const empty = make('div', '', 'empty')
      empty.append(icon('devices'), make('span', hub ? ui('还没有配对的设备。完成配对后，可以在这里管理权限。', 'No devices paired yet. Manage permissions here after pairing.') : ui('还未连接工作台，请添加电脑。', 'Add a computer to receive tasks.')))
      list.append(empty)
    }
    for (const p of peers) {
      const row = peerRow(p, v, hub)
      row.dataset.id = p.ID
      list.append(row)
      if (focusedPeer === p.ID) {
        Array.from(row.querySelectorAll('button')).find(b => b.textContent === focus.textContent)?.focus({preventScroll:true})
      }
    }
  }

  async function readPanel(action) {
    const r = await fetch(endpoint, {
      method:action ? 'POST' : 'GET',
      headers:{'X-Lifeagent-Admin':'1', 'Content-Type':'application/json',
        ...(action?.Op === 'personal-legacy' ? {'X-Lifeagent-Pair':'personal-legacy'} : {})},
      body:JSON.stringify(action),
      cache:'no-store', signal:lifetime.signal,
    })
    if (r.status === 404 || (r.ok && !r.headers.get('content-type')?.includes('json'))) {
      throw Error(ui('本机未开启任务执行。请返回工作台，在执行电脑上检查设置。', 'Task execution is disabled. Check the settings on the computer that will run your tasks.'))
    }
    if (!r.ok) throw Error(statusLabel((await r.text()).trim()))
    return r.json()
  }

  async function openDesktop(v) {
    // A successful switch authorizes this computer to receive tasks. Read
    // access is checked separately, including after a previous denial.
    notice(message('正在确认工作台访问权限…', 'Checking workspace access…'))
    const check = new AbortController()
    const stop = () => check.abort()
    lifetime.signal.addEventListener('abort', stop)
    const timer = setTimeout(stop, 9000)
    let status
    try {
      const res = await fetch('/api/desktop-workspace', {cache:'no-store', redirect:'error', signal:check.signal})
      if (res.ok && res.headers.get('content-type')?.includes('json')) status = await res.json()
    } catch { /* A missing reply must never redirect the user's page. */ }
    finally {
      clearTimeout(timer)
      lifetime.signal.removeEventListener('abort', stop)
    }
    if (lifetime.signal.aborted) return
    const path = desktopPath(v, status)
    if (path) {
      window.location.assign(path)
      return
    }
    if (status && (status.scope !== v.DesktopScope || status.tasksOnly)) {
      notice(message('本机连接已在其他页面更改，请重新选择工作台。', 'The connection changed in another tab. Choose the workspace again.'), true)
      return
    }
    const name = status?.name || v.Peers?.find(p => p.ID === v.Active)?.Name
    const computer = status?.computerName || v.Name
    notice(status?.state === 'needs_access'
      ? message(`目前只能接任务。在「${name}」打开「设备配对 → 已配对设备」，找到「${computer}」，点「允许访问工作台」。再回这里点「打开工作台」。`,
        `Tasks only. On ${name}, open Pair devices → Paired devices. Find ${computer} and choose Allow workspace access, then return here and select Open workspace.`)
      : status?.state === 'unsupported'
      ? message('目前只能接任务。请更新并完全重启两端的小刺，再点「打开工作台」。', 'Tasks only. Update and restart Moki on both computers, then select Open workspace.')
      : status?.state === 'revoked'
      ? message('对方已取消配对。请切回本机，移除原连接，再重新配对。', 'The pairing was revoked. Switch back to this computer, remove the old connection and pair again.')
      : message('暂时连不上工作台。请检查两台电脑和网络，再点「打开工作台」。', 'Workspace unavailable. Check both computers and the network, then select Open workspace.'), true)
  }

  function completed(a, v, reminder, savedPersonal) {
    if (['pair', 'personal', 'personal-legacy'].includes(a.Op)) {
      usePersonal = false
      if (a.Address) {
        try {
          const kind = a.Relay ? 'relay' : 'direct'
          localStorage.setItem(kind, a.Address)
          localStorage.setItem('last', kind)
        } catch { /* A storage failure does not undo a submitted request. */ }
        el('legacydigits').value = ''
      }
      selectedHub = null
      previousEntry = ''
      el('digits').value = ''
      nodeHint()
      el('advancedNode').open = false
    }
    if (a.Op === 'relay') {
      el('secret').value = ''
      el('options').open = false
      if (v.Network) { chooseNetwork(true); el('across').focus() }
      el('server').value = v.Managed ? '' : v.Address
    }
    const saved = v.Embedded && v.WorkbenchCapable ? message('已保存配对。可以随时点「加入工作台」。', 'Paired. Choose Join workspace when ready.')
      : message('已保存。点「切换」开始为它接任务。', 'Saved. Choose Switch to receive tasks from this computer.')
    notice({
      display:message('已更新公开名称。', 'Public name updated.'),
      switch:a.ID === 'off' ? message('已断开。', 'Disconnected.')
        : a.TasksOnly && v.TasksOnly ? message('本机只接任务，默认打开本机工作台。', 'Tasks only. This computer will open its local workspace by default.')
        : message('已切换本机接收任务的工作台。', 'Task source changed.'),
      personal:savedPersonal ? saved
        : v.Requests?.some(q => q.Personal && q.Address === a.Target)
          ? message('这次连接需要在目标电脑允许配对。', 'This connection requires approval on the other computer.')
          : message('尚未确认保存，请刷新工作台列表核对。', 'Refresh task sources to check whether pairing succeeded.'),
      'personal-legacy':message('两台电脑已核对并保存配对，本机任务来源未变。', 'Both computers verified and paired. Your current Hub stays connected.'),
      'approve-personal':message('已允许这台设备配对。', 'Pairing approved.'),
      'confirm-personal':saved,

      approve:reminder ? message(`已允许，请在对方电脑输入 ${reminder} 确认保存。`, `Approved. Enter ${reminder} on the other computer to confirm and save.`) : message('已允许这台手机连接。请在手机上查看工作台。', 'Phone paired. Open the workspace on your phone.'),
      relay:v.Address ? message('中继已启用。检测通过后可生成跨网邀请。', 'Relay enabled. Create an invitation once the connection check passes.') : message('已停用中继，保留已配对设备。', 'Relay disabled. Paired devices are saved.'),
      paths:v.Auto ? message('已启用局域网和 Tailscale，后台会自动检测。', 'LAN and Tailscale enabled. Checks run in the background.') : message('已保留所选直连。', 'Kept the selected direct connection.'),
      confirm:saved,
      pair:message('请求已发出，请在两台电脑上核对数字。', 'Request sent. Verify the digits on both computers.'),
      deny:message('已取消这次配对。', 'Pairing canceled.'), revoke:message('已撤销设备授权。', 'Device access revoked.'), forget:message('已移除这个 Hub。', 'Hub removed.'),
      manage:a.Manage ? message('已允许这台手机管理工作台。', 'This phone can now manage the workspace.') : message('已关闭这台手机的管理权限。', 'Management access removed for this phone.'),
      workbench:a.Workbench ? message('已允许访问工作台。请在那台电脑打开工作台。', 'Workspace access granted. Open the workspace on the other computer.')
        : message('已关闭工作台访问。这台电脑仍可接任务。', 'Workspace access removed. This computer can still receive tasks.'),
    }[a.Op] || '')
    if (a.Op === 'pair') el('requests').querySelector('input[inputmode]')?.focus()
    if (a.Op === 'invite') el(ready ? (share ? 'copyInvite' : 'copyCode') : 'cancelCode').focus({preventScroll:true})
    if (a.Op === 'cancel-invite') el(across ? 'across' : 'generate').focus({preventScroll:true})
  }

  let busy = false, reading = false, version = 0
  async function update(a, join = false) {
    if (busy || (reading && !a)) return
    const seq = ++version
    const before = lastView
    let nextDesktop
    reading = true
    const reminder = a?.Op === 'approve' && pending.get(a.ID)?.querySelector('strong')?.textContent
    if (a) {
      busy = true
      el('content').setAttribute('aria-busy', 'true')
      labels.delete(el('notice').firstChild)
      el('notice').replaceChildren(caption('正在处理…', 'Working…'))
    }
    try {
      const browsing = !a && lastView?.Role === 'node' && el('addSource').open && !document.hidden
      const v = await readPanel(browsing ? {Op:'browse'} : a)
      if (seq !== version) return
      if (a?.Op === 'check') requestedAt = Math.floor(Date.now() / 1000)
      if (a?.Op === 'paths' || a?.Op === 'invite') autoChanged = false
      const savedPersonal = a?.Op === 'personal' && (!!v.SavedPeerID || !v.WorkbenchCapable && newPersonalPeer(v, lastView, a.Target))
      const paired = savedPersonal || ['personal-legacy', 'confirm', 'confirm-personal'].includes(a?.Op)
      const added = paired ? v.Peers?.filter(p => v.SavedPeerID ? p.ID === v.SavedPeerID : !lastView?.Peers?.some(old => old.ID === p.ID)) : []
      if (a) rememberNote(a, v, savedPersonal)
      paint(v)
      el('offline').hidden = true
      if (a) completed(a, v, reminder, savedPersonal)
      if (a?.Op === 'switch') {
        window.dispatchEvent(new Event('lifeagent:desktop-check'))
        if (a.TasksOnly !== undefined) {
          if (v.Active !== a.ID || !!v.TasksOnly !== a.TasksOnly || !v.WorkbenchCapable) {
            notice(message('未确认切换结果，请核对工作台和连接方式。', 'Check the workspace and connection mode. The change could not be confirmed.'), true)
          } else if (!a.TasksOnly) await openDesktop(v)
        }
      }
      if (paired && v.Role === 'node') {
        el('addSource').open = false
        if (join) nextDesktop = savedDesktop(a, before, v)
        if (nextDesktop) return
        const item = added?.length === 1 && Array.from(el('list').children).find(row => row.dataset.id === added[0].ID)
        if (item) item.querySelector('.go')?.focus()
        else el('addSource').querySelector('summary').focus()
      }
    } catch (e) {
      if (seq !== version) return
      if (a?.Op === 'switch') {
        const before = lastView?.Active
        const current = await readPanel().catch(() => null)
        if (seq !== version) return
        if (current) paint(current)
        notice(switchFailure(e.message, before, current, a.ID, a.TasksOnly), true)
        return
      }
      // A rejected code consumes the request. A failed connection can be retried.
      if (['approve','confirm','approve-personal','confirm-personal','personal-legacy'].includes(a?.Op)) {
        const fresh = await readPanel().catch(() => null)
        if (fresh && seq === version) paint(fresh)
      }
      if (seq !== version) return
      if (a?.Op === 'personal' || a?.Op === 'personal-legacy') el('useCode').focus({preventScroll:true})
      const reason = e instanceof TypeError ? ui('无法连接本机服务。请确认工作台正在运行。', 'Local service unavailable. Check that the workspace is running.') : e.message
      if (a) notice(reason, true)
      else {
        el('loading').hidden = true
        el('offline').hidden = false
        el('offline').firstElementChild.textContent = reason
        el('status').textContent = ui('本机服务离线', 'Local service offline')
        el('status').removeAttribute('data-online')
        el('relay-status').textContent = ''
        el('content').hidden = true
      }
    } finally {
      if (seq === version) {
        reading = busy = false
        el('content').removeAttribute('aria-busy')
        if (nextDesktop) void update(desktopSwitch(lastView, nextDesktop))
      }
    }
  }
  el('retry').onclick = () => update()
  update()
  const onVisibilityChange = () => { if (!document.hidden) update() }
  document.addEventListener('visibilitychange', onVisibilityChange)
  const poll = setInterval(() => update(), 2000)
  return {
    setLanguage,
    dispose() {
      version++
      document.removeEventListener('visibilitychange', onVisibilityChange)
      lifetime.abort()
      clearInterval(clock)
      clearInterval(poll)
    },
  }
}
