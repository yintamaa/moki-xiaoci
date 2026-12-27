import { test } from "node:test";
import assert from "node:assert/strict";
import { matchesNearbyCode, personalMethod, samePersonalHub, newPersonalPeer, pairedDevice, savedTitle, switchFailure, savedDesktop, desktopPath, desktopSwitch } from "../../pkg/pairpanel/panel.js";

test("paired computers show a public name while retaining the exact registration for approvals", () => {
  const peer = {Name:"node-a", Computer:"  书房  "};
  assert.deepEqual(pairedDevice(peer),{title:"书房",registration:"node-a"});
  assert.deepEqual(pairedDevice({...peer,Name:"node-b"}),{title:"书房",registration:"node-b"});
  for (const update of [{Mobile:true},{Computer:""},{Computer:undefined},{Computer:"node-a"}]) {
    assert.deepEqual(pairedDevice({...peer,...update}),{title:"node-a",registration:""});
  }
});

test("saved workspaces use a local nickname, current verified title or registration, never a stale discovery name", () => {
  const host = {ID:"desk-a", Name:"same.local", Computer:"书房"};
  const other = {...host, ID:"desk-b", Computer:"客厅"};
  const key = "moki.hub-note.personal";
  const ref = "moki.saved-hub-note.desk-a";
  const storage = new Map([[ref,JSON.stringify({key,display:"过期名称"})], [key," 我的主机 "]]);
  const read = k => storage.get(k);
  assert.equal(savedTitle(host,read),"我的主机");
  assert.equal(savedTitle(other,read),"客厅");
  storage.delete(key);
  assert.equal(savedTitle(host,read),"书房");
  assert.equal(savedTitle({...host,Computer:"卧室"},read),"卧室");
  assert.equal(savedTitle({...host,Computer:undefined},read),"same.local");
  storage.set(ref,"broken");
  assert.equal(savedTitle(host,read),"书房");
  storage.set(ref,JSON.stringify({key:"other.setting"}));
  storage.set("other.setting","不得显示");
  assert.equal(savedTitle(host,read),"书房");
  assert.equal(savedTitle(other,()=>{ throw new Error("disabled"); }),"客厅");
});

test("a selected Hub accepts only its own direct pairing code and port", () => {
  const lan = "https://192.168.1.8:32160";
  assert.ok(matchesNearbyCode("gO08-803n qk8n", lan));
  assert.ok(matchesNearbyCode("H230173NQK8N", "https://100.64.12.1:32167"));
  for (const code of ["", "ABCDEF", "123456789", "G008813NQK8N", "G008903NQK8N",
    "H230173NQK8N", "G00880ZZZZZZ", "life-agent:pair:3:xx"]) {
    assert.equal(matchesNearbyCode(code, lan), false, code);
  }
});

test("ongoing Tailscale visibility does not authorize a label, a LAN code, or another source", () => {
  const origin = "https://100.64.12.1:32167";
  const code = "H230173NQK8N";
  assert.equal(matchesNearbyCode("ABCDEF", origin), false);
  assert.equal(matchesNearbyCode("G008803NQK8N", origin), false);
  assert.equal(matchesNearbyCode(code, origin), true);
  assert.equal(matchesNearbyCode(code, "https://100.64.12.2:32167"), false);
});

test("a personal Hub requires a local method and the same fresh target", () => {
  const row = { ID: "key", Address: "https://100.64.12.1:32167", Path: "tailscale",
    Display: "书房", Machine: "Mac", Device: "a".repeat(64), Pin: "1".repeat(64), Method: "personal" };
  assert.ok(personalMethod(row) && samePersonalHub({ ...row }, row));
  assert.equal(samePersonalHub(row, null), false);
  for (const [key, value] of Object.entries({ ID: "new", Address: row.Address + "0", Path: "lan",
    Display: "another", Machine: "laptop", Device: "b".repeat(64), Pin: "2".repeat(64), Method: "personal-legacy" })) {
    assert.equal(samePersonalHub({ ...row, [key]: value }, row), false, key);
  }
  for (const changed of [{ Method: "" }, { Device: "" }, { Path: "relay" }, { Path: "lan" },
    { Pin: "" }, { Pin: "broken" }, { Method: "personal-legacy" }]) {
    assert.equal(personalMethod({ ...row, ...changed }), false);
  }
  const legacy = { ...row, Method: "personal-legacy", Pin: undefined };
  assert.ok(personalMethod(legacy));
  assert.equal(samePersonalHub(legacy, row), false);
});

test("a new personal pairing is reported only for the selected, newly saved Hub", () => {
  const target = "https://100.64.12.1:32167";
  const hub = { ID: "new", Address: target };
  assert.ok(newPersonalPeer({ Peers: [hub] }, {}, target));
  assert.ok(newPersonalPeer({ Peers: [{ ID: "new", Routes: { Tailscale: target } }] }, {}, target));
  assert.equal(newPersonalPeer({ Requests: [hub] }, {}, target), false);
  assert.equal(newPersonalPeer({ Peers: [hub] }, { Peers: [hub] }, target), false);
  assert.equal(newPersonalPeer({ Peers: [hub] }, {}, target + "0"), false);
  assert.equal(newPersonalPeer({ Peers: [hub, { ...hub, ID: "second" }] }, {}, target), false);
});

test("joining requires workspace access, including an upgrade from tasks only, without changing legacy switches", () => {
  const desktop = {Role:"node",Embedded:true,WorkbenchCapable:true};
  const join = {Op:"switch",ID:"peer",TasksOnly:false,Workbench:true};
  assert.deepEqual(desktopSwitch(desktop,"peer"),join);
  assert.deepEqual(desktopSwitch({...desktop,Active:"peer",TasksOnly:true},"peer",false),join);
  assert.deepEqual(desktopSwitch(desktop,"peer",true),{Op:"switch",ID:"peer",TasksOnly:true});
  for (const id of ["off","local","legacy"]) {
    assert.deepEqual(desktopSwitch(desktop,id),{Op:"switch",ID:id});
  }
  for (const update of [{Embedded:false},{WorkbenchCapable:false},{Role:"hub"}]) {
    assert.deepEqual(desktopSwitch({...desktop,...update},"peer"),{Op:"switch",ID:"peer"});
  }
});

test("workspace checks preserve the exact recovery, including already-translated failures", () => {
  const cases = [
    ["这台电脑已经加入其他工作台。请让新电脑直接加入保存会话的电脑。", /new computer directly/],
    ["选中的电脑已经加入其他工作台。请直接选择保存会话的电脑。", /selected computer.+sessions are saved/],
    ["其他电脑已获准访问本机工作台。请让新电脑加入这里。如需更换主电脑，请先在已配对设备关闭其他电脑的工作台访问。", /turn off workspace access.+Paired devices/],
    ["暂时无法核对工作台，请稍后重试。", /verify the workspace/],
    ["选中的电脑还未允许访问工作台。请在那台电脑的已配对设备中允许访问工作台，再回来加入。只想接任务可在高级与详情中选择只接任务。", /Paired devices.*Tasks only/],
    ["选中的电脑还不支持共享工作台。请先在那台电脑上更新小刺。", /Update Moki on that computer/],
  ];
  for (const [message, caption] of cases) {
    const feedback = error => switchFailure(error, "local", {Active:"local"}, "other", false);
    const result = feedback(message);
    assert.equal(result.zh,message);
    assert.match(result.en,caption);
    assert.deepEqual(feedback(result.en),result);
    assert.match(switchFailure(message,"local",{Active:"third"},"other").en,/changed elsewhere/);
  }
});

test("a lost switch reply does not claim the previous source is still active without checking it", () => {
  const feedback = (message, active) => switchFailure(message, "local", active && { Active: active }, "other");
  assert.match(feedback("websocket: bad handshake", "local").zh, /来源未变.*网络/);
  assert.match(feedback("请等待任务和审批结束", "local").zh, /审批/);
  assert.match(feedback("节点尚未获准或已撤销", "local").zh, /重新配对/);
  assert.match(feedback("timeout", null).zh, /无法确认/);
  assert.match(feedback("timeout", "other").en, /changed/);
  assert.match(feedback("timeout", "third").en, /elsewhere/);
  const same = {Active:"other", WorkbenchCapable:true};
  assert.match(switchFailure("timeout", "other", same, "other", true).zh, /打开工作台/);
  assert.match(switchFailure("timeout", "other", {...same,TasksOnly:true}, "other", false).zh, /只接任务/);
});

test("only the peer acknowledged by this pairing can be joined, even with identical names and addresses", () => {
  const peer = { ID:"desktop", Name:"Office", Address:"https://desk.test" };
  const before = { Role:"node", WorkbenchCapable:true, Embedded:true, Active:"local", Requests:[{Key:"request", ...peer}] };
  const after = { ...before, SavedPeerID:peer.ID, Peers:[peer, {...peer, ID:"different"}], Requests:[] };
  const personal = { Op:"personal", Target:peer.Address, Workbench:true };
  const confirm = { Op:"confirm", ID:"request" };
  for (const action of [confirm, {...confirm, Op:"confirm-personal"}, personal]) {
    assert.equal(savedDesktop(action, before, after), peer.ID);
    for (const diff of [{ SavedPeerID:undefined }, { SavedPeerID:"local" }, { SavedPeerID:"other" },
      { Peers:[{...peer, Mobile:true}] }, { Role:"hub" }, { Embedded:false }, { Active:"other" },
      { WorkbenchCapable:false }, { TasksOnly:true }]) {
      assert.equal(savedDesktop(action, before, {...after, ...diff}), undefined, JSON.stringify(diff));
    }
    assert.equal(savedDesktop(action, {...before, WorkbenchCapable:undefined}, after), undefined);
  }
  assert.equal(savedDesktop(confirm, before, {...after, SavedPeerID:"different"}), undefined);
  assert.equal(savedDesktop({...confirm, ID:"other"}, before, after), undefined);
  assert.equal(savedDesktop({...personal, Workbench:false}, before, after), undefined);
  assert.equal(savedDesktop({...personal, Op:"personal-legacy"}, before, after), undefined);
});

test("receiving tasks does not open a stale, unsupported, unreachable or unauthorized workbench", () => {
  const scope = "a".repeat(32);
  const view = { DesktopScope:scope, WorkbenchCapable:true, Embedded:true };
  const ready = { scope, state:"ready" };
  assert.equal(desktopPath(view, ready), "/desk/" + scope + "/");
  assert.equal(desktopPath(view, {...ready, href:"https://other.example"}), "/desk/" + scope + "/");
  for (const state of ["offline", "revoked", "unsupported", "needs_access", "local"]) {
    assert.equal(desktopPath(view, { ...ready, state }), undefined);
  }
  assert.equal(desktopPath(view, undefined), undefined);
  assert.equal(desktopPath(view, {...ready, scope:"b".repeat(32)}), undefined);
  assert.equal(desktopPath(view, {...ready, tasksOnly:true}), undefined);
  for (const diff of [{ DesktopScope:undefined }, { WorkbenchCapable:false }, { Embedded:false }, { TasksOnly:true }]) {
    assert.equal(desktopPath({...view,...diff}, ready), undefined);
  }
});
