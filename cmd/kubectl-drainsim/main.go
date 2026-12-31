package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/drainsim-project/kube-drainsim/internal/analyze"
	"github.com/drainsim-project/kube-drainsim/internal/collect"
	"github.com/drainsim-project/kube-drainsim/internal/output"
	"github.com/spf13/pflag"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"

	// kubectl처럼 kubeconfig의 auth-provider(oidc)를 쓸 수 있도록 인증 플러그인을 등록합니다.
	_ "k8s.io/client-go/plugin/pkg/client/auth"
)

func main() {
	if err := run(context.Background(), os.Args[1:], os.Stdout, newClient); err != nil {
		fmt.Fprintf(os.Stderr, "kubectl-drainsim: %s\n", output.ErrorText(err))
		os.Exit(1)
	}
}

type clientFactory func(kubeconfig, contextName string) (kubernetes.Interface, error)

func run(ctx context.Context, args []string, stdout io.Writer, makeClient clientFactory) error {
	flags := pflag.NewFlagSet("kubectl drainsim", pflag.ContinueOnError)
	flags.SetOutput(io.Discard)
	kubeconfig := flags.String("kubeconfig", "", "Path to the kubeconfig file")
	contextName := flags.String("context", "", "Kubeconfig context to use")
	format := flags.StringP("output", "o", "table", "Output format (table or json)")
	var opts analyze.DrainOptions
	flags.BoolVar(&opts.Force, "force", false, "Consider pods with no controller or a missing DaemonSet for eviction (default false)")
	flags.BoolVar(&opts.IgnoreDaemonSets, "ignore-daemonsets", true, "Skip pods managed by an existing DaemonSet")
	flags.BoolVar(&opts.DeleteEmptyDirData, "delete-emptydir-data", true, "Assume deletion of emptyDir data is allowed")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, pflag.ErrHelp) {
			_, err := fmt.Fprintf(stdout, "Usage: kubectl drainsim <node> [flags]\n\n"+
				"Analyze a node without changing the cluster.\n"+
				"Use --ignore-daemonsets=false --delete-emptydir-data=false to match the kubectl drain defaults.\n\nFlags:\n%s", flags.FlagUsages())
			return err
		}
		return err
	}
	if flags.NArg() != 1 || strings.TrimSpace(flags.Arg(0)) == "" {
		return errors.New("expected one node name; see kubectl drainsim --help")
	}
	if *format != "table" && *format != "json" {
		return fmt.Errorf("unsupported output format %q (expected table or json)", *format)
	}

	client, err := makeClient(*kubeconfig, *contextName)
	if err != nil {
		return fmt.Errorf("configure Kubernetes client: %w", err)
	}
	snapshot, err := collect.Pods(ctx, client, flags.Arg(0))
	if err != nil {
		return err
	}
	snapshot.PDBs, err = collect.PDBs(ctx, client, snapshot.Pods)
	if err != nil {
		return err
	}

	verdicts := analyze.Analyze(snapshot, opts)
	if *format == "json" {
		err = output.JSON(stdout, snapshot.NodeName, verdicts)
	} else {
		err = output.Table(stdout, verdicts)
	}
	if err != nil {
		return fmt.Errorf("write %s output: %w", *format, err)
	}
	return nil
}

func newClient(kubeconfig, contextName string) (kubernetes.Interface, error) {
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	rules.ExplicitPath = kubeconfig
	overrides := &clientcmd.ConfigOverrides{CurrentContext: contextName}
	config, err := clientcmd.NewNonInteractiveDeferredLoadingClientConfig(rules, overrides).ClientConfig()
	if err != nil {
		return nil, err
	}
	return kubernetes.NewForConfig(config)
}
