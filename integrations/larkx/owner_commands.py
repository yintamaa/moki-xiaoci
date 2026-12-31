"""Local LarkAgentX connector add-on. Loaded in one registered plugin process.

Keep Feishu live-event provenance and native thread placement on the plugin
side. No login, file changes, new socket, implicit reactions or second reader.
"""
import hashlib
import os
import runpy
import sys
import threading
from collections import OrderedDict

entry = sys.argv.pop(1)
sys.argv[0] = entry
sys.path.insert(0, os.path.join(os.path.dirname(entry), "..", "src"))
from larkx_persona import connector, main


def clean(value):
    return "" if not value or value == "0" else str(value)


def proof(row):
    fields = ("chat", "id", "sender", "type", "text", "root", "parent")
    data = [str(row.get(key) or "") for key in fields]
    return hashlib.sha256(repr(data).encode()).hexdigest()


def visible(row):
    return row and not (row.get("deleted") or row.get("recalled") or row.get("type") == "SYSTEM")


class OwnerConnector(main.Connector):
    def __init__(self, *args, **kwargs):
        super().__init__(*args, **kwargs)
        self._live_lock = threading.RLock()
        self._pushed = None
        self._owner_events = OrderedDict()
        self.methods["owner.context"] = self.owner_context
        self.methods["owner.reply"] = self.owner_reply

    def status(self, p):
        return dict(super().status(p), owner_commands=1)

    def _on_live(self, m, *args, **kwargs):
        # on_message wakes the archive reader just before _maybe_agent. Make
        # the proof visible alongside this row, never attach one to catch-up.
        if self._own_fresh(m):
            with self._live_lock:
                self._pushed = m
                try:
                    return super()._on_live(m, *args, **kwargs)
                finally:
                    self._pushed = None
        return super()._on_live(m, *args, **kwargs)

    def _maybe_agent(self, m, *args, **kwargs):
        # Moki accepts owner commands through the archive. There is no
        # Persona channel.receive grant, so do not send a progress reaction.
        me = self._own_fresh(m)
        if not me:
            return False
        if (not visible(m) or m.get("at_all") or m.get("at_missing") or m.get("history_only") or m.get("chat_kind_unknown")
                or m.get("sender_type") not in (None, "", "user") or self._is_outgoing(m)):
            return False
        with self._live_lock:
            # Newer releases also invoke this hook for recent catch-up rows.
            # Only grant proof to the very object delivered by _on_live.
            if self._pushed is not m:
                return False
            self._owner_events[(m["chat"], m["id"])] = (self._account_gen, proof(m))
            while len(self._owner_events) > 1024:
                self._owner_events.popitem(last=False)
        return True

    def _batch(self, chat, rows):
        out = super()._batch(chat, rows)
        by_id = {m["id"]: m for m in rows if m.get("mine")}
        for item in out["messages"]:
            m = by_id.get(item["id"])
            if not visible(m) or not self._own_fresh(m):
                continue
            with self._live_lock:
                live = self._owner_events.get((chat, m["id"]))
            if live != (self._account_gen, proof(m)):
                continue
            parent, root = clean(m.get("parent")), clean(m.get("root"))
            event = {"parent": parent, "root": root, "proof": live[1], "sent_micros": int(m["at"] * 1_000_000),
                     "topic": bool(m.get("in_topic") or m.get("position", 0) < 0 or out["chat"].get("topic"))}
            mention = connector.mention_request(m["text"], m.get("mentions"), m["sender"])
            if mention is not None:
                event["mention"] = mention
            item["owner_event"] = event
        return out

    def _owner_row(self, p):
        chat = p["chat"]
        row = self._same_chat_message(chat, p["message_id"])
        if (not self._signed_in or not visible(row) or not row["mine"]
                or not self._account_id or row["sender"] != self._account_id
                or self._is_excluded(chat) or proof(row) != p["proof"]):
            raise connector.RpcError("无法核实本人指令", "invalid_params")
        return row

    def owner_context(self, p):
        row = self._owner_row(p)
        chat = row["chat"]
        root, parent = clean(row.get("root")), clean(row.get("parent"))
        topic = self._in_topic(row, root)
        self._fill_missing(row, [parent, root] if topic else [parent])
        quoted = self._same_chat_message(chat, parent)
        earlier = []
        if topic and root:
            first = self._same_chat_message(chat, root)
            if first:
                earlier.append(first)
            earlier.extend(self.store.topic_messages(chat, root, 0, 40))
        elif not parent:
            earlier = self.store.messages(chat, row["position"], 16)
        lines = {}
        for m in earlier:
            if (not visible(m) or m["chat"] != chat or m["id"] in (row["id"], parent)
                    or m["at"] >= row["at"] or not m["text"] or not topic and m.get("in_topic")):
                continue
            if not topic and m["mine"] and (
                    any(t.lstrip().startswith("/") for t in connector._command_texts(m))
                    or connector.mention_request(m["text"], m.get("mentions"), m["sender"]) is not None
                    or "AI 代答" in m["text"] or self._has_reply_suffix(m["text"].rstrip())):
                continue
            lines[m["id"]] = {"id": m["id"], "at": connector.rfc3339(m["at"]),
                              "me": m["mine"], "text": m["text"][:1000]}
        recent = list(lines.values())
        if len(recent) > 8:
            recent = recent[:1] + recent[-7:] if topic else recent[-8:]
        out = {"id": row["id"], "chat": chat, "topic": topic, "lines": recent}
        if visible(quoted) and quoted["at"] <= row["at"]:
            out["quote"] = quoted["text"][:4000]
        if topic and root and root != row["id"] and not visible(self._same_chat_message(chat, root)):
            out["missing"] = True
        return out

    def owner_reply(self, p):
        row = self._owner_row(p)
        placement = p["placement"]
        if placement not in ("request", "quoted", "chat") or not p.get("client_id"):
            raise connector.RpcError("无法核实回复目标", "invalid_params")
        root = clean(row.get("root"))
        target, threaded = self._reply_target(row, placement != "chat")
        if self._in_topic(row, root):
            if not root or root != target:
                raise connector.RpcError("无法核实话题", "invalid_params")
        elif placement == "quoted":
            target = root or clean(row.get("parent")) or row["id"]
        else:
            target = row["id"]
        if target != row["id"] and not visible(self._same_chat_message(row["chat"], target)):
            raise connector.RpcError("无法核实原消息", "invalid_params")
        return self._channel_out("moki-command:" + p["client_id"], row["chat"], p["text"],
                                 target, reply_in_thread=threaded, account=row["sender"])


# New plugin builds can roll out independently. Never assume a connector with
# different primitives understands this optional protocol.
if (hasattr(connector, "mention_request") and hasattr(connector, "_command_texts") and all(hasattr(main.Connector, attr) for attr in (
        "_own_fresh", "_batch", "_on_live", "_maybe_agent", "_is_outgoing", "_same_chat_message",
        "_in_topic", "_fill_missing", "_reply_target", "_channel_out", "_is_excluded", "_has_reply_suffix"))):
    main.Connector = OwnerConnector
runpy.run_path(entry, run_name="__main__")
