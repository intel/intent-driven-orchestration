# Approving custom KPI telemetry endpoints

Custom `KPIProfile.spec.props.endpoint` URLs require administrator approval through
`IDO_ALLOWED_KPI_ENDPOINTS` on the planner container. Set it to a comma-separated
list of complete HTTP(S) URLs, for example:

```yaml
env:
  - name: IDO_ALLOWED_KPI_ENDPOINTS
    value: "http://prometheus-service.telemetry:9090/api/v1/query"
```

The default is an empty list: custom endpoints are rejected and the profile is
marked unresolved. The scheme, host, port, and path must match an approved entry
exactly. Credentials, query strings, and fragments are rejected. Query parameters
are supplied by the controller. HTTP redirects are not followed, including for
administrator-supplied default profiles. Approve only telemetry services controlled
by a trusted operator, with stable DNS and appropriate access controls. Private
cluster telemetry addresses can be approved explicitly. The default profiles loaded
from the administrator's queries file retain their configured endpoints.
