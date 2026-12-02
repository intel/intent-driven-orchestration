#!/usr/bin/env bash
# Generate private credential files and Secret manifests without deploying them.
set -euo pipefail
umask 077
namespace="${1:-ido}"
output="${2:-private-plugin-secrets}"
if [[ -e "$output" ]]; then
    echo "Output already exists; select a new private directory." >&2
    exit 1
fi
mkdir -m 700 -p "$output"
openssl rand -hex 32 | tr -d '\n' > "$output/auth-token"
openssl req -x509 -newkey rsa:3072 -nodes -sha256 -days 365 \
    -subj '/CN=IDO Plugin CA' -keyout "$output/ca.key" -out "$output/ca.crt" \
    -addext 'basicConstraints=critical,CA:TRUE' -addext 'keyUsage=critical,keyCertSign,cRLSign'
kubectl create secret generic plugin-auth-secret \
    --from-file="auth-token=$output/auth-token" --dry-run=client -o yaml > "$output/auth-secret.yaml"
for workload in planner rmpod-actuator scaleout-actuator cpu-scale-actuator energy-actuator rdt-actuator; do
    case "$workload" in
        planner) service=plugin-manager-service ;;
        rmpod-actuator) service=rmpod-actuator-service ;;
        scaleout-actuator) service=scaleout-actuator-service ;;
        cpu-scale-actuator) service=cpu-scale-actuator-service ;;
        energy-actuator) service=energy-actuator-service ;;
        rdt-actuator) service=rdt-actuator-service ;;
    esac
    openssl req -new -newkey rsa:2048 -nodes -subj "/CN=$service" \
        -keyout "$output/$workload.key" -out "$output/$workload.csr"
    cat > "$output/$workload.ext" <<EXT
basicConstraints=critical,CA:FALSE
keyUsage=critical,digitalSignature,keyEncipherment
extendedKeyUsage=serverAuth,clientAuth
subjectAltName=DNS:$service,DNS:$service.$namespace,DNS:$service.$namespace.svc,DNS:$service.$namespace.svc.cluster.local
EXT
    openssl x509 -req -sha256 -days 90 -in "$output/$workload.csr" \
        -CA "$output/ca.crt" -CAkey "$output/ca.key" -CAcreateserial \
        -extfile "$output/$workload.ext" -out "$output/$workload.crt"
    kubectl create secret generic "plugin-tls-$workload" \
        --from-file="tls.crt=$output/$workload.crt" \
        --from-file="tls.key=$output/$workload.key" \
        --from-file="ca.crt=$output/ca.crt" --dry-run=client -o yaml > "$output/$workload-secret.yaml"
done
