package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
)

func TestRunFormats(t *testing.T) {
	const reason = "PDB web-pdb: disruptionsAllowed=0, desiredHealthy=1 >= expectedPods=1"
	for _, format := range []string{"table", "json"} {
		t.Run(format, func(t *testing.T) {
			client := blockedClient()
			args := []string{"worker-1", "--kubeconfig", "test-config", "--context", "test-context"}
			if format == "json" {
				args = append(args, "-o", "json")
			}
			var stdout bytes.Buffer
			err := run(context.Background(), args, &stdout, func(kubeconfig, contextName string) (kubernetes.Interface, error) {
				if kubeconfig != "test-config" || contextName != "test-context" {
					t.Fatalf("got kubeconfig %q and context %q", kubeconfig, contextName)
				}
				return client, nil
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, action := range client.Actions() {
				if verb := action.GetVerb(); verb != "get" && verb != "list" {
					t.Fatalf("unexpected API request: %#v", action)
				}
			}
			if format == "table" {
				lines := strings.Split(strings.TrimSpace(stdout.String()), "\n")
				if len(lines) != 2 || strings.Join(strings.Fields(lines[0]), " ") != "NAMESPACE POD RESULT REASON" ||
					strings.Join(strings.Fields(lines[1]), " ") != "shop web-1 blocked "+reason {
					t.Fatalf("unexpected table: %q", stdout.String())
				}
				return
			}
			var report struct {
				Node string `json:"node"`
				Pods []struct {
					Namespace string   `json:"namespace"`
					Name      string   `json:"name"`
					Result    string   `json:"result"`
					PDBs      []string `json:"pdbs"`
					Reason    string   `json:"reason"`
				} `json:"pods"`
			}
			if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
				t.Fatalf("invalid JSON %q: %v", stdout.String(), err)
			}
			if report.Node != "worker-1" || len(report.Pods) != 1 {
				t.Fatalf("unexpected report: %s", stdout.String())
			}
			pod := report.Pods[0]
			if pod.Namespace != "shop" || pod.Name != "web-1" || pod.Result != "blocked" ||
				len(pod.PDBs) != 1 || pod.PDBs[0] != "web-pdb" || pod.Reason != reason {
				t.Fatalf("unexpected Pod result: %#v", pod)
			}
		})
	}
}

func TestRunArgumentErrors(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "missing node", want: "expected one node name"},
		{name: "empty node", args: []string{" "}, want: "expected one node name"},
		{name: "extra node", args: []string{"worker-1", "worker-2"}, want: "expected one node name"},
		{name: "invalid output", args: []string{"worker-1", "-o", "yaml"}, want: "unsupported output format"},
		{name: "unknown option", args: []string{"worker-1", "--force"}, want: "unknown flag"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout bytes.Buffer
			err := run(context.Background(), tt.args, &stdout, func(string, string) (kubernetes.Interface, error) {
				t.Fatal("invalid arguments must not create a client")
				return nil, nil
			})
			if err == nil || !strings.Contains(err.Error(), tt.want) || stdout.Len() != 0 {
				t.Fatalf("got output %q and error %v, want error containing %q", stdout.String(), err, tt.want)
			}
		})
	}
}

func TestRunHelp(t *testing.T) {
	var stdout bytes.Buffer
	err := run(context.Background(), []string{"--help"}, &stdout, func(string, string) (kubernetes.Interface, error) {
		t.Fatal("help must not create a client")
		return nil, nil
	})
	if err != nil || !strings.Contains(stdout.String(), "kubectl drainsim <node>") || !strings.Contains(stdout.String(), "--output") {
		t.Fatalf("got help %q and error %v", stdout.String(), err)
	}
}

func TestRunCollectionErrors(t *testing.T) {
	t.Run("missing node", func(t *testing.T) {
		var stdout bytes.Buffer
		err := run(context.Background(), []string{"missing-node"}, &stdout, func(string, string) (kubernetes.Interface, error) {
			return blockedClient(), nil
		})
		if !apierrors.IsNotFound(err) || stdout.Len() != 0 {
			t.Fatalf("got output %q and error %v, want a node NotFound error", stdout.String(), err)
		}
	})

	t.Run("PDB list forbidden", func(t *testing.T) {
		client := blockedClient()
		forbidden := apierrors.NewForbidden(policyv1.Resource("poddisruptionbudgets"), "", errors.New("denied"))
		client.PrependReactor("list", "poddisruptionbudgets", func(ktesting.Action) (bool, runtime.Object, error) {
			return true, nil, forbidden
		})
		var stdout bytes.Buffer
		err := run(context.Background(), []string{"worker-1", "-o", "json"}, &stdout, func(string, string) (kubernetes.Interface, error) {
			return client, nil
		})
		if !errors.Is(err, forbidden) || !strings.Contains(err.Error(), `namespace "shop"`) || stdout.Len() != 0 {
			t.Fatalf("got output %q and error %v, want a PDB lookup error", stdout.String(), err)
		}
	})
}

func TestRunEmptyNode(t *testing.T) {
	client := fake.NewClientset(&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "worker-empty"}})
	var stdout bytes.Buffer
	err := run(context.Background(), []string{"worker-empty", "-o", "json"}, &stdout, func(string, string) (kubernetes.Interface, error) {
		return client, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Node string            `json:"node"`
		Pods []json.RawMessage `json:"pods"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil || report.Node != "worker-empty" || report.Pods == nil || len(report.Pods) != 0 {
		t.Fatalf("got %q and parse error %v, want an empty pods array", stdout.String(), err)
	}
}

// newClient는 클라이언트를 만들 때 API 서버에 접속하지 않으므로 127.0.0.1:1로 요청을 보내지 않습니다.
func TestNewClientOIDCAuthProvider(t *testing.T) {
	kubeconfig := filepath.Join(t.TempDir(), "config")
	const data = `apiVersion: v1
kind: Config
clusters:
- name: test
  cluster:
    server: https://127.0.0.1:1
    insecure-skip-tls-verify: true
contexts:
- name: test
  context:
    cluster: test
    user: test
current-context: test
users:
- name: test
  user:
    auth-provider:
      name: oidc
      config:
        idp-issuer-url: https://issuer.invalid
        client-id: drainsim-test
`
	if err := os.WriteFile(kubeconfig, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := newClient(kubeconfig, ""); err != nil {
		t.Fatalf("newClient with an oidc auth-provider kubeconfig: %v", err)
	}
}

func blockedClient() *fake.Clientset {
	labels := map[string]string{"app": "web"}
	return fake.NewClientset(
		&corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "worker-1"}},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "web-1", Labels: labels,
				OwnerReferences: []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "ReplicaSet", Name: "web", Controller: new(true)}}},
			Spec:   corev1.PodSpec{NodeName: "worker-1"},
			Status: corev1.PodStatus{Phase: corev1.PodRunning, Conditions: []corev1.PodCondition{{Type: corev1.PodReady, Status: corev1.ConditionTrue}}},
		},
		&policyv1.PodDisruptionBudget{
			ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "web-pdb", Generation: 1},
			Spec:       policyv1.PodDisruptionBudgetSpec{Selector: &metav1.LabelSelector{MatchLabels: labels}},
			Status:     policyv1.PodDisruptionBudgetStatus{ObservedGeneration: 1, CurrentHealthy: 1, DesiredHealthy: 1, ExpectedPods: 1},
		},
	)
}
