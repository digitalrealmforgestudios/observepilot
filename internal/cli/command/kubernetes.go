package command

import (
	"net/url"

	"github.com/spf13/cobra"

	"github.com/digitalrealmforgestudios/observepilot/internal/cli/application/server"
	"github.com/digitalrealmforgestudios/observepilot/internal/shared/contract"
)

func kubernetesCmd(a *App) *cobra.Command {
	cmd := &cobra.Command{Use: "kubernetes", Aliases: []string{"k8s"}, Short: "Inspect Kubernetes clusters and workloads"}
	var namespace, cluster string

	list := func(use, short, path string, headers []string, row func(contract.Resource) []string) *cobra.Command {
		c := &cobra.Command{
			Use:   use,
			Short: short,
			RunE: func(cmd *cobra.Command, args []string) error {
				q := url.Values{}
				if namespace != "" {
					q.Set("attr.k8s.namespace.name", namespace)
				}
				if cluster != "" {
					q.Set("attr.k8s.cluster.name", cluster)
				}
				items, err := server.ResourcesOfType(ctx(cmd), a.Client, path, "", q)
				if err != nil {
					return err
				}
				rows := make([][]string, 0, len(items))
				for _, r := range items {
					rows = append(rows, row(r))
				}
				return a.Printer.Print(items, headers, rows)
			},
		}
		return c
	}
	pf := cmd.PersistentFlags()
	pf.StringVarP(&namespace, "namespace", "n", "", "namespace filter")
	pf.StringVar(&cluster, "cluster", "", "cluster name filter")

	cmd.AddCommand(
		list("clusters", "List clusters", "/api/v1/kubernetes/clusters", []string{"CLUSTER", "VERSION", "UID", "STATE"},
			func(r contract.Resource) []string {
				return []string{attr(r, "k8s.cluster.name"), attr(r, "k8s.version"), attr(r, "k8s.cluster.uid"), r.State}
			}),
		list("nodes", "List nodes", "/api/v1/kubernetes/nodes", []string{"NODE", "STATE", "ROLE", "KUBELET", "CPU", "MEMORY", "PRESSURE", "CLUSTER"},
			func(r contract.Resource) []string {
				return []string{r.Name, r.State, attr(r, "k8s.node.role"), attr(r, "k8s.node.kubelet_version"), attr(r, "k8s.node.cpu.allocatable"),
					attr(r, "k8s.node.memory.allocatable"), attr(r, "k8s.node.pressure"), attr(r, "k8s.cluster.name")}
			}),
		list("namespaces", "List namespaces", "/api/v1/kubernetes/namespaces", []string{"NAMESPACE", "STATE", "CLUSTER"},
			func(r contract.Resource) []string { return []string{r.Name, r.State, attr(r, "k8s.cluster.name")} }),
		list("pods", "List pods", "/api/v1/kubernetes/pods", []string{"NAMESPACE", "POD", "PHASE", "READY", "RESTARTS", "NODE", "WORKLOAD"},
			func(r contract.Resource) []string {
				return []string{attr(r, "k8s.namespace.name"), attr(r, "k8s.pod.name"), attr(r, "k8s.pod.phase"), attr(r, "k8s.pod.ready"),
					attr(r, "k8s.pod.restarts"), attr(r, "k8s.node.name"), attr(r, "k8s.owner")}
			}),
		list("deployments", "List workloads (deployments, statefulsets, daemonsets, jobs)", "/api/v1/kubernetes/workloads",
			[]string{"NAMESPACE", "KIND", "NAME", "STATE", "DESIRED", "READY", "AVAILABLE", "UPDATED"},
			func(r contract.Resource) []string {
				desired := attr(r, "k8s.replicas.desired") + attr(r, "k8s.daemonset.desired")
				ready := attr(r, "k8s.replicas.ready") + attr(r, "k8s.daemonset.ready")
				return []string{attr(r, "k8s.namespace.name"), r.Type, r.Name, r.State, desired, ready, attr(r, "k8s.replicas.available"), attr(r, "k8s.replicas.updated")}
			}),
	)

	var ef logFlags
	events := &cobra.Command{
		Use:   "events",
		Short: "Show Kubernetes events",
		RunE: func(cmd *cobra.Command, args []string) error {
			ef.Source, ef.Namespace = "kubernetes_events", namespace
			return runLogs(cmd, a, ef)
		},
	}
	ef.bind(events, false)

	var lf logFlags
	logsC := &cobra.Command{
		Use:   "logs <pod>",
		Short: "Show (or follow) pod logs",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			lf.Pod, lf.Namespace, lf.Source = args[0], namespace, "kubernetes"
			return runLogs(cmd, a, lf)
		},
	}
	lf.bind(logsC, false)
	cmd.AddCommand(events, logsC)
	return cmd
}
