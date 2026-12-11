import argparse
import json
import math
from http.server import BaseHTTPRequestHandler, HTTPServer

from joblib import load
from threadpoolctl import threadpool_limits

from train_decision_tree import DEFAULT_BOOSTING_ARTIFACT, transaction_features


def scoring_handler(model, threshold: float) -> type[BaseHTTPRequestHandler]:
    fraud_column = model.classes_.tolist().index(True)

    class ScoringHandler(BaseHTTPRequestHandler):
        def do_GET(self) -> None:
            if self.path != "/healthz":
                self.send_error(404)
                return
            self.send_response(204)
            self.end_headers()

        def do_POST(self) -> None:
            if self.path != "/score":
                self.send_error(404)
                return

            try:
                length = int(self.headers["Content-Length"])
                if not 0 < length <= 4096:
                    raise ValueError("Invalid request length")
                tx = json.loads(self.rfile.read(length))
                features = transaction_features(tx)
                probability = float(model.predict_proba([features])[0, fraud_column])
            except (KeyError, TypeError, ValueError):
                self.send_error(400, "Invalid transaction")
                return

            body = json.dumps(
                {
                    "probability": probability,
                    "block": probability >= threshold,
                    "threshold": threshold if math.isfinite(threshold) else None,
                }
            ).encode("utf-8")
            self.send_response(200)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.end_headers()
            self.wfile.write(body)

    return ScoringHandler


def main() -> None:
    parser = argparse.ArgumentParser(description="Serve the locally trained gradient boosting model.")
    parser.add_argument("--host", default="127.0.0.1", help="Address to listen on")
    parser.add_argument("--port", type=int, default=8082, help="Port to listen on")
    args = parser.parse_args()
    try:
        artifact = load(DEFAULT_BOOSTING_ARTIFACT)
    except FileNotFoundError:
        parser.exit(1, "Run train_decision_tree.py --export-boosting first.\n")

    handler = scoring_handler(artifact["model"], artifact["threshold"])
    with threadpool_limits(limits=1, user_api="openmp"), HTTPServer((args.host, args.port), handler) as server:
        print(f"Gradient boosting scorer listening on http://{args.host}:{server.server_port}", flush=True)
        try:
            server.serve_forever()
        except KeyboardInterrupt:
            pass


if __name__ == "__main__":
    main()
