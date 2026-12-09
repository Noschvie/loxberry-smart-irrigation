# SPDX-License-Identifier: AGPL-3.0-or-later
# Copyright (c) 2026 Noschvie
# Smart Irrigation Service – https://github.com/Noschvie/smart-irrigation-service

import json
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


ISSUER = "http://127.0.0.1:18081/realms/test"


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path != "/realms/test/.well-known/openid-configuration":
            self.send_error(404)
            return
        body = json.dumps(
            {
                "issuer": ISSUER,
                "authorization_endpoint": "http://127.0.0.1:18081/authorize",
                "token_endpoint": ISSUER + "/token",
                "jwks_uri": ISSUER + "/keys",
                "end_session_endpoint": "http://127.0.0.1:18081/logout",
            }
        ).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *_):
        pass


ThreadingHTTPServer(("0.0.0.0", 18081), Handler).serve_forever()
