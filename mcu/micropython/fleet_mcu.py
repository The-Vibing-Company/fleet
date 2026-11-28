"""Zero-dependency MicroPython client for Fleet central server."""
import time
try:
    import ujson as json
except ImportError:
    import json
try:
    import urequests as requests
except ImportError:
    import requests


class FleetMCU:
    def __init__(self, server_url, token, node_id, name=None, hardware="MicroPython", tags=None):
        self.server = server_url.rstrip("/")
        self.token = token
        self.node_id = node_id
        self.name = name or node_id
        self.hardware = hardware
        self.tags = tags or ["micropython"]
        self.actions = {}
        self.action_schemas = []
        self.streams = []
        self.telemetry_keys = []

    def action(self, name, description="", params=None):
        def decorator(fn):
            self.actions[name] = fn
            self.action_schemas.append({
                "name": name,
                "description": description,
                "params": params or {},
            })
            return fn
        return decorator

    def declare_stream(self, name="camera", fmt="mjpeg"):
        self.streams.append({"name": name, "format": fmt})

    def _headers(self, content_type="application/json"):
        return {
            "Authorization": "Bearer " + self.token,
            "Content-Type": content_type,
        }

    def capabilities(self):
        return {
            "actions": self.action_schemas,
            "streams": self.streams,
            "telemetry": self.telemetry_keys,
        }

    def ping(self, telemetry=None):
        if telemetry:
            self.telemetry_keys = list(telemetry.keys())
        payload = json.dumps({
            "name": self.name,
            "hardware": self.hardware,
            "tags": self.tags,
            "capabilities": self.capabilities(),
            "telemetry": telemetry or {},
        })
        url = "{}/api/v1/mcu/{}/ping".format(self.server, self.node_id)
        resp = requests.post(url, data=payload, headers=self._headers())
        try:
            body = resp.json()
        finally:
            resp.close()

        for cmd in body.get("commands", []):
            self._handle_command(cmd)

    def _handle_command(self, cmd):
        req_id = cmd.get("req_id")
        act = cmd.get("action")
        params = cmd.get("params") or {}
        fn = self.actions.get(act)
        if fn is None:
            self.post_result(req_id, False, error="unknown action: " + str(act))
            return
        try:
            data = fn(params)
            self.post_result(req_id, True, data=data or {})
        except Exception as exc:
            self.post_result(req_id, False, error=str(exc))

    def post_result(self, req_id, ok, data=None, error=""):
        payload = json.dumps({
            "req_id": req_id,
            "ok": bool(ok),
            "error": error,
            "data": data or {},
        })
        url = "{}/api/v1/mcu/{}/result".format(self.server, self.node_id)
        resp = requests.post(url, data=payload, headers=self._headers())
        resp.close()

    def push_frame(self, jpeg_bytes, stream_name="camera"):
        url = "{}/api/v1/mcu/{}/stream/{}".format(self.server, self.node_id, stream_name)
        resp = requests.post(url, data=jpeg_bytes, headers=self._headers("image/jpeg"))
        resp.close()

    def run_forever(self, telemetry_fn=None, poll_interval_s=1.0, stream_fn=None):
        while True:
            try:
                tel = telemetry_fn() if telemetry_fn else {}
                self.ping(tel)
                if stream_fn:
                    frame = stream_fn()
                    if frame:
                        self.push_frame(frame)
            except Exception as exc:
                print("fleet_mcu loop error:", exc)
            time.sleep(poll_interval_s)
