# APM on Kubernetes

The node agent (DaemonSet, `deployments/kubernetes/agent`) exposes its OTLP
receiver on **host ports 4317 / 4318** of every node
(`receivers.otlp.grpc_listen: 0.0.0.0:4317`, `http_listen: 0.0.0.0:4318` in
`node.yaml`). Pods send to the agent on their own node, which adds node
metadata, buffers on disk and forwards with the agent identity.

```yaml
spec:
  containers:
    - name: checkout
      env:
        - name: NODE_IP
          valueFrom: { fieldRef: { fieldPath: status.hostIP } }
        - name: POD_NAME
          valueFrom: { fieldRef: { fieldPath: metadata.name } }
        - name: POD_NAMESPACE
          valueFrom: { fieldRef: { fieldPath: metadata.namespace } }
        - name: OTEL_EXPORTER_OTLP_ENDPOINT
          value: http://$(NODE_IP):4318
        - name: OTEL_EXPORTER_OTLP_PROTOCOL
          value: http/protobuf
        - name: OTEL_SERVICE_NAME
          value: checkout
        - name: OTEL_RESOURCE_ATTRIBUTES
          value: deployment.environment=production,k8s.namespace.name=$(POD_NAMESPACE),k8s.pod.name=$(POD_NAME)
```

## OpenTelemetry Operator (auto-instrumentation)

```yaml
apiVersion: opentelemetry.io/v1alpha1
kind: Instrumentation
metadata:
  name: observepilot
spec:
  exporter:
    endpoint: http://$(NODE_IP):4318
  env:
    - name: NODE_IP
      valueFrom: { fieldRef: { fieldPath: status.hostIP } }
  propagators: [tracecontext, baggage]
  sampler: { type: parentbased_always_on }
```

Annotate workloads: `instrumentation.opentelemetry.io/inject-java: "observepilot"`
(or `-nodejs`, `-python`, `-dotnet`, `-go`).

## Network policy

The agent's NetworkPolicy allows ingress only on 4317 / 4318. If your
cluster restricts pod egress, allow traffic from application namespaces to
the node IPs on those ports.

## Without host ports

When host ports are not allowed (some managed clusters), deploy an
OpenTelemetry Collector as a Deployment and export to the platform with an
ingestion key (see [instrumentation.md](instrumentation.md#existing-opentelemetry-collector)).

## Platform on Kubernetes

`deployments/kubernetes/platform/platform.yaml` exposes the OTLP/gRPC
receiver on service port 4317 (`otlp-grpc`, h2c) and configures
`OBSERVEPILOT_API_TELEMETRY_TEMPO_URL`. Deploy Tempo (Helm chart
`grafana/tempo`, `multitenancyEnabled: true`) and use the collector
configuration from `deployments/observability/otel-collector/config.yaml`.
