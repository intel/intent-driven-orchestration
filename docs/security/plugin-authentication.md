# Plugin authentication and TLS

All plugin registration and callback RPCs require the shared
`IDO_PLUGIN_AUTH_TOKEN` and mutual TLS. The planner and every actuator need
`IDO_PLUGIN_TLS_CERT`, `IDO_PLUGIN_TLS_KEY`, and `IDO_PLUGIN_TLS_CA` pointing to
PEM files. Issue separate certificates with both server and client authentication
usages from a dedicated plugin CA. Each certificate's DNS SAN must include that
component's Service name. Only trusted planner and actuator workloads may obtain
these credentials; possession of them authorizes participation in planning.

The example manifests reference `plugin-auth-secret` and a separate
`plugin-tls-<pod-name>` Secret for each component. No example password is installed.
For a local deployment, generate credentials and Secret manifests with OpenSSL and
kubectl, then apply them before starting the workloads:

```sh
bash hack/create_plugin_secrets.sh ido
kubectl apply -n ido -f private-plugin-secrets/ --recursive=false
kubectl apply -n ido -f artefacts/deploy/manifest.yaml
# Apply the desired actuator manifests in the same namespace.
```

Only the `*-secret.yaml` files in that directory are Kubernetes manifests. The
kubectl directory operation reads YAML files. Keep the generated directory private;
it also contains the CA private key, which must never be mounted in a workload or
committed. In production, use your certificate and Secret management system and
rotate the shared token and certificates through a coordinated workload restart.
The sample leaf certificates expire after 90 days. TLS verifies endpoint DNS names
and peer certificates; plaintext peers, untrusted CAs, missing or incorrect tokens,
and the old sample token are rejected. Plugins may only propose actions matching
their registered name and cannot register over a built-in actuator's name.
