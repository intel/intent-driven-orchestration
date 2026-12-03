#!/usr/bin/env python3
"""Generate fresh MongoDB Secret manifests; redirect stdout to a private file."""
import base64
import json
import secrets


def secret(name, data):
    return {
        "apiVersion": "v1", "kind": "Secret", "metadata": {"name": name},
        "type": "Opaque", "data": {
            key: base64.b64encode(value.encode()).decode()
            for key, value in data.items()
        },
    }


def main():
    password = secrets.token_hex(32)
    username = "ido"
    documents = [
        secret("mongo-admin-secret", {
            "username": "ido-admin", "password": secrets.token_hex(32)}),
        secret("mongo-auth-secret", {
            "username": username, "password": password,
            "MONGO_URL": f"mongodb://{username}:{password}@planner-mongodb-service:27017/intents?authSource=intents&authMechanism=SCRAM-SHA-256",
        }),
    ]
    # JSON is also valid YAML; separate documents for kubectl apply.
    print("\n---\n".join(json.dumps(doc, indent=2) for doc in documents))


if __name__ == "__main__":
    main()
