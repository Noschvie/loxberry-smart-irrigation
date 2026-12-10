# SPDX-License-Identifier: AGPL-3.0-or-later
# Copyright (c) 2026 Noschvie
# Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

# Simulated Keycloak realm "test" for test/viewer/image-check.sh: serves only
# the OpenID discovery document. Usage: keycloak_mock.py [PORT] (default 18081).

import json
import sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


PORT = int(sys.argv[1]) if len(sys.argv) > 1 else 18081
BASE = "http://127.0.0.1:%d" % PORT
ISSUER = BASE + "/realms/test"


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path != "/realms/test/.well-known/openid-configuration":
            self.send_error(404)
            return
        body = json.dumps(
            {
                "issuer": ISSUER,
                "authorization_endpoint": BASE + "/authorize",
                "token_endpoint": ISSUER + "/token",
                "jwks_uri": ISSUER + "/keys",
                "end_session_endpoint": BASE + "/logout",
            }
        ).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *_):
        pass


ThreadingHTTPServer(("0.0.0.0", PORT), Handler).serve_forever()
