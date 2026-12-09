// Starter manifests for the "Create" dialog and the static resource catalog
// used when the agent cannot answer k8s.resources (older agents).

import type { K8sResourceType } from "@/types/api";

export interface Template {
  id: string;
  label: string;
  yaml: (ns: string) => string;
}

export const TEMPLATES: Template[] = [
  {
    id: "deployment",
    label: "Deployment + Service",
    yaml: (ns) => `apiVersion: apps/v1
kind: Deployment
metadata:
  name: web
  namespace: ${ns}
  labels:
    app.kubernetes.io/name: web
spec:
  replicas: 2
  selector:
    matchLabels:
      app.kubernetes.io/name: web
  template:
    metadata:
      labels:
        app.kubernetes.io/name: web
    spec:
      containers:
        - name: web
          image: nginx:1.27-alpine
          ports:
            - containerPort: 80
          resources:
            requests:
              cpu: 50m
              memory: 64Mi
            limits:
              cpu: 500m
              memory: 256Mi
          readinessProbe:
            httpGet:
              path: /
              port: 80
---
apiVersion: v1
kind: Service
metadata:
  name: web
  namespace: ${ns}
spec:
  selector:
    app.kubernetes.io/name: web
  ports:
    - port: 80
      targetPort: 80
`,
  },
  {
    id: "service",
    label: "Service (ClusterIP)",
    yaml: (ns) => `apiVersion: v1
kind: Service
metadata:
  name: my-service
  namespace: ${ns}
spec:
  type: ClusterIP
  selector:
    app.kubernetes.io/name: my-app
  ports:
    - name: http
      port: 80
      targetPort: 8080
`,
  },
  {
    id: "configmap",
    label: "ConfigMap",
    yaml: (ns) => `apiVersion: v1
kind: ConfigMap
metadata:
  name: app-config
  namespace: ${ns}
data:
  LOG_LEVEL: info
  app.properties: |
    feature.x=true
    timeout=30s
`,
  },
  {
    id: "secret",
    label: "Secret",
    yaml: (ns) => `apiVersion: v1
kind: Secret
metadata:
  name: app-secret
  namespace: ${ns}
type: Opaque
# stringData takes plain text; the API server stores it base64-encoded in data.
stringData:
  DATABASE_URL: postgres://app:change-me@db:5432/app
  API_TOKEN: change-me
`,
  },
  {
    id: "ingress",
    label: "Ingress",
    yaml: (ns) => `apiVersion: networking.k8s.io/v1
kind: Ingress
metadata:
  name: web
  namespace: ${ns}
spec:
  rules:
    - host: app.example.com
      http:
        paths:
          - path: /
            pathType: Prefix
            backend:
              service:
                name: web
                port:
                  number: 80
`,
  },
  {
    id: "cronjob",
    label: "CronJob",
    yaml: (ns) => `apiVersion: batch/v1
kind: CronJob
metadata:
  name: nightly-task
  namespace: ${ns}
spec:
  schedule: "0 2 * * *"
  concurrencyPolicy: Forbid
  successfulJobsHistoryLimit: 3
  failedJobsHistoryLimit: 3
  jobTemplate:
    spec:
      backoffLimit: 2
      template:
        spec:
          restartPolicy: OnFailure
          containers:
            - name: task
              image: busybox:1.36
              command: ["sh", "-c", "date; echo done"]
`,
  },
  {
    id: "job",
    label: "Job",
    yaml: (ns) => `apiVersion: batch/v1
kind: Job
metadata:
  name: one-off
  namespace: ${ns}
spec:
  backoffLimit: 1
  ttlSecondsAfterFinished: 3600
  template:
    spec:
      restartPolicy: Never
      containers:
        - name: job
          image: busybox:1.36
          command: ["sh", "-c", "echo hello"]
`,
  },
  {
    id: "pvc",
    label: "PersistentVolumeClaim",
    yaml: (ns) => `apiVersion: v1
kind: PersistentVolumeClaim
metadata:
  name: data
  namespace: ${ns}
spec:
  accessModes: ["ReadWriteOnce"]
  resources:
    requests:
      storage: 5Gi
`,
  },
  {
    id: "hpa",
    label: "HorizontalPodAutoscaler",
    yaml: (ns) => `apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata:
  name: web
  namespace: ${ns}
spec:
  scaleTargetRef:
    apiVersion: apps/v1
    kind: Deployment
    name: web
  minReplicas: 2
  maxReplicas: 10
  metrics:
    - type: Resource
      resource:
        name: cpu
        target:
          type: Utilization
          averageUtilization: 70
`,
  },
  {
    id: "namespace",
    label: "Namespace",
    yaml: () => `apiVersion: v1
kind: Namespace
metadata:
  name: my-namespace
`,
  },
  {
    id: "networkpolicy",
    label: "NetworkPolicy (default deny ingress)",
    yaml: (ns) => `apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: default-deny-ingress
  namespace: ${ns}
spec:
  podSelector: {}
  policyTypes: ["Ingress"]
`,
  },
  {
    id: "serviceaccount",
    label: "ServiceAccount",
    yaml: (ns) => `apiVersion: v1
kind: ServiceAccount
metadata:
  name: my-app
  namespace: ${ns}
`,
  },
  { id: "blank", label: "Blank", yaml: () => "" },
];

const t = (id: string, kind: string, resource: string, category: string, namespaced = true, group = "", version = "v1"): K8sResourceType => ({
  id,
  kind,
  resource,
  category,
  namespaced,
  group,
  version,
  verbs: ["get", "list", "watch", "create", "update", "patch", "delete"],
});

/** Used when k8s.resources is not available (kinds the agent always knows). */
export const FALLBACK_RESOURCES: K8sResourceType[] = [
  t("pod", "Pod", "pods", "workloads"),
  t("deployment", "Deployment", "deployments", "workloads", true, "apps"),
  t("statefulset", "StatefulSet", "statefulsets", "workloads", true, "apps"),
  t("daemonset", "DaemonSet", "daemonsets", "workloads", true, "apps"),
  t("replicaset", "ReplicaSet", "replicasets", "workloads", true, "apps"),
  t("job", "Job", "jobs", "workloads", true, "batch"),
  t("cronjob", "CronJob", "cronjobs", "workloads", true, "batch"),
  t("horizontalpodautoscaler", "HorizontalPodAutoscaler", "horizontalpodautoscalers", "workloads", true, "autoscaling", "v2"),
  t("service", "Service", "services", "network"),
  t("ingress", "Ingress", "ingresses", "network", true, "networking.k8s.io"),
  t("configmap", "ConfigMap", "configmaps", "config"),
  t("secret", "Secret", "secrets", "config"),
  t("serviceaccount", "ServiceAccount", "serviceaccounts", "access"),
  t("persistentvolumeclaim", "PersistentVolumeClaim", "persistentvolumeclaims", "storage"),
  t("namespace", "Namespace", "namespaces", "cluster", false),
  t("node", "Node", "nodes", "cluster", false),
];

export const CATEGORY_ORDER = ["workloads", "network", "config", "storage", "access", "cluster", "custom"];
export const CATEGORY_LABEL: Record<string, string> = {
  workloads: "Workloads",
  network: "Network",
  config: "Config",
  storage: "Storage",
  access: "Access control",
  cluster: "Cluster",
  custom: "Custom resources",
};

export const SCALABLE = new Set(["deployment", "statefulset", "replicaset"]);
export const RESTARTABLE = new Set(["deployment", "statefulset", "daemonset"]);

/** Normalises a kind id / Kind / plural resource to a singular lower-case alias (actions key on it). */
export function kindKey(kind: string): string {
  const base = kind.split(".")[0];
  // A Kind ("Ingress", "StorageClass") is already singular.
  if (/^[A-Z]/.test(base)) return base.toLowerCase();
  const k = base.toLowerCase();
  if (FALLBACK_RESOURCES.some((r) => r.id === k)) return k;
  if (k.endsWith("sses") || k.endsWith("xes")) return k.slice(0, -2);
  if (k.endsWith("ies")) return k.slice(0, -3) + "y";
  return k.endsWith("s") ? k.slice(0, -1) : k;
}
