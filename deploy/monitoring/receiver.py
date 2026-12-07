"""Local notification inbox. Replace with an authorized delivery endpoint for production."""
import json
from http.server import BaseHTTPRequestHandler, HTTPServer
from pathlib import Path

class Receiver(BaseHTTPRequestHandler):
    def do_POST(self):
        if self.path != "/alerts":
            self.send_error(404)
            return
        size = int(self.headers.get("Content-Length", "0"))
        if size > 1048576:
            self.send_error(413)
            return
        payload = json.loads(self.rfile.read(size))
        with Path("/data/alerts.jsonl").open("a") as output:
            output.write(json.dumps(payload) + "\n")
        print(json.dumps({"received": payload.get("status"), "alerts": len(payload.get("alerts", []))}), flush=True)
        self.send_response(204)
        self.end_headers()

HTTPServer(("0.0.0.0", 9095), Receiver).serve_forever()
