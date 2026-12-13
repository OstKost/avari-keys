import json, urllib.request

with open("/etc/avari-server-gate/token", encoding="utf-8") as f:
    token = f.read().strip()
if not token:
    raise SystemExit("Gate token is empty")
class NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None


opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), NoRedirect())


def call(method, path, body=None):
    data = None if body is None else json.dumps(body).encode()
    req = urllib.request.Request(
        "http://127.0.0.1:9081/v1" + path,
        data=data,
        method=method,
        headers={"Authorization": "Bearer " + token, "Content-Type": "application/json"},
    )
    try:
        with opener.open(req, timeout=180) as res:
            return json.load(res)
    except Exception:
        raise SystemExit("Gate " + method + " " + path + " failed")


call("POST", "/installation", {})
cfg = call("GET", "/config")
bindings = cfg.get("portBindings")
revision = cfg.get("revision")
if not isinstance(bindings, list) or not revision:
    raise SystemExit("Gate config lacks bindings or revision")
if not any(b.get("port") == 28443 and b.get("protocol") == "TCP" for b in bindings if isinstance(b, dict)):
    call(
        "PUT",
        "/config",
        {
            "base_revision": revision,
            "config": {"portBindings": bindings + [{"port": 28443, "protocol": "TCP"}]},
        },
    )
status = call("GET", "/status")
if not isinstance(status, dict):
    raise SystemExit("Gate status is malformed")
mita = status.get("mita")
if not isinstance(mita, dict) or type(mita.get("proxy_running")) is not bool:
    raise SystemExit("Gate status lacks boolean mita.proxy_running")
if not mita["proxy_running"]:
    if "users" not in cfg:
        raise SystemExit("Gate config lacks users; refusing Mieru cold start")
    users = cfg["users"]
    # Gate v1.0.0 encodes an empty user summary slice as JSON null.
    if users is None:
        users = []
    if not isinstance(users, list):
        raise SystemExit("Gate config lacks users; refusing Mieru cold start")
    if not users:
        print("mieru_awaiting_first_user")
        raise SystemExit(0)
    call("POST", "/service", {"action": "start"})
