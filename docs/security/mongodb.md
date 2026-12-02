# Authenticated MongoDB knowledge base

Before deploying the planner, generate independent administrator and application
credentials and create their Secrets in the planner namespace:

```sh
umask 077
python3 hack/create_mongo_secrets.py > private-mongo-secrets.yaml
kubectl apply -n ido -f private-mongo-secrets.yaml
kubectl apply -n ido -f artefacts/deploy/manifest.yaml
```

The MongoDB Pod starts with authorization enabled. On an empty data directory,
the official image creates the administrator and the initialization script creates
an application user with `readWrite` access only to `intents`. The planner and all
five actuator manifests receive the authenticated `MONGO_URL` from
`mongo-auth-secret`; their Python analytics inherit the same URI. Administrator
credentials are mounted only into MongoDB. Do not put credentials in ConfigMaps.
Go model readers reject credentialless URIs and do not fall back to anonymous access.

The NetworkPolicy allows TCP/27017 only from Pods labeled
`ido.intel.com/mongo-client: "true"` in the same namespace. Use a CNI that enforces
NetworkPolicy and restrict who can create Pods or read Secrets in that namespace.
Only trusted planner, actuator, and analytics processes may write prediction models;
a compromised authenticated model writer remains inside this trust boundary.
For an external database, supply a URI with authentication and verified TLS in the
Secret. Match credentials used to bootstrap a separately hosted database.

Existing MongoDB data directories must have authentication users provisioned before
switching clients. Image initialization scripts run only on a fresh database;
changing a Kubernetes Secret alone does not rotate an existing database user's
password. Back up existing data, provision users through an authorized database
session, then update Secrets and restart clients. The shipped Pod uses `emptyDir`,
so recreating it discards its knowledge base; preserve needed data before replacing
that Pod. Keep generated manifests private and outside version control.
