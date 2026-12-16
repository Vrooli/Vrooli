"""Check live Portal proxy and catalog routing without contacting a remote host."""
from http.client import HTTPConnection
import json
import sys
from urllib.parse import urlsplit


def check(port: int):
    def resolve(host: str, gateway=False):
        conn = HTTPConnection("127.0.0.1", port, timeout=15)
        try:
            conn.request("POST", "/vrooli.portal.v1.surfaces.ApplicationCatalogService/ResolveApplication",
                         json.dumps(dict(scenario="web-console", instanceVariant="live", useGateway=gateway)),
                         {"Host": host, "Content-Type": "application/json"})
            response = conn.getresponse()
            assert response.status == 200, (host, response.status)
            target = json.load(response)
            assert target["application"]["scenario"] == "web-console"
            assert target["instanceVariant"] == "live"
            return target["url"]
        finally:
            conn.close()

    local = urlsplit(resolve(f"localhost:{port}"))
    assert local.hostname == "localhost" and local.scheme == "http" and local.port
    assert resolve(f"192.168.1.2:{port}") == f"http://192.168.1.2:{local.port}"
    assert resolve("portal.example.test") == "https://web-console.example.test"
    assert resolve(f"localhost:{port}", gateway=True) == "/apps/web-console/proxy/"
    print("Web Console live instance resolved for loopback, simulated LAN and tunnel hosts, and Portal gateway")


if __name__ == "__main__":
    check(int(sys.argv[1]))
