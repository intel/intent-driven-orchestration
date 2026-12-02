# Intent namespace boundary

Create each Intent in the same namespace as the Deployment or ReplicaSet it manages.
Use the workload name in `spec.targetRef.name`, for example `orders`. The controller
also accepts the legacy `tenant/orders` form when the Intent itself is in `tenant`.
References to other namespaces, including `kube-system`, are rejected before any
workload lookup, telemetry query, or planning. Updating an accepted Intent to an
invalid target removes its previous version from active management. To manage a
workload in another namespace, create the Intent there using permissions for that
namespace.
