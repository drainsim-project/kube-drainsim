package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
)

func runReadOnly(t *testing.T, client *fake.Clientset, args []string) []byte {
	t.Helper()
	args = append(args, "--kubeconfig", "test-config", "--context", "test-context")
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
	return stdout.Bytes()
}

func TestRunFormats(t *testing.T) {
	const reason = "PDB web-pdb: disruptionsAllowed=0, desiredHealthy=1 >= expectedPods=1"
	for _, format := range []string{"table", "json"} {
		t.Run(format, func(t *testing.T) {
			args := []string{"worker-1"}
			if format == "json" {
				args = append(args, "-o", "json")
			}
			stdout := runReadOnly(t, blockedClient(), args)
			if format == "table" {
				lines := strings.Split(strings.TrimSpace(string(stdout)), "\n")
				if len(lines) != 2 || strings.Join(strings.Fields(lines[0]), " ") != "NAMESPACE POD RESULT REASON" ||
					strings.Join(strings.Fields(lines[1]), " ") != "shop web-1 blocked "+reason {
					t.Fatalf("unexpected table: %q", stdout)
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
			if err := json.Unmarshal(stdout, &report); err != nil {
				t.Fatalf("invalid JSON %q: %v", stdout, err)
			}
			if report.Node != "worker-1" || len(report.Pods) != 1 {
				t.Fatalf("unexpected report: %s", stdout)
			}
			pod := report.Pods[0]
			if pod.Namespace != "shop" || pod.Name != "web-1" || pod.Result != "blocked" ||
				len(pod.PDBs) != 1 || pod.PDBs[0] != "web-pdb" || pod.Reason != reason {
				t.Fatalf("unexpected Pod result: %#v", pod)
			}
		})
	}
}

func TestRunDrainOptions(t *testing.T) {
	// 소유자가 있는 DaemonSet Pod와 emptyDir을 쓰는 컨트롤러 없는 Pod를 함께 두어
	// 세 옵션의 기본값과 우선순위를 구분합니다.
	node := &corev1.Node{ObjectMeta: metav1.ObjectMeta{Name: "worker-1"}}
	emptyDir := []corev1.Volume{{VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}}}
	daemonSet := &appsv1.DaemonSet{ObjectMeta: metav1.ObjectMeta{Namespace: "ops", Name: "agent"}}
	agentPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "ops", Name: "agent-1",
			OwnerReferences: []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "DaemonSet", Name: "agent", Controller: new(true)}}},
		Spec:   corev1.PodSpec{NodeName: node.Name, Volumes: emptyDir},
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
	debugPod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "debug"},
		Spec:       corev1.PodSpec{NodeName: node.Name, Volumes: emptyDir},
		Status:     corev1.PodStatus{Phase: corev1.PodRunning},
	}

	type verdict struct{ Namespace, Name, Result, Reason string }
	skipped := verdict{"ops", "agent-1", "skipped", "DaemonSet (--ignore-daemonsets)"}
	needsIgnore := verdict{"ops", "agent-1", "needs-flag", "managed by DaemonSet ops/agent (--ignore-daemonsets required)"}
	needsForce := verdict{"shop", "debug", "needs-flag", "no controller (--force)"}
	needsDelete := verdict{"shop", "debug", "needs-flag", "uses emptyDir (--delete-emptydir-data required)"}
	evictable := verdict{"shop", "debug", "evictable", "no matching PDB"}
	tests := []struct {
		name string
		args []string
		want []verdict
	}{
		{name: "defaults", args: []string{"worker-1"}, want: []verdict{skipped, needsForce}},
		{
			name: "explicit defaults",
			args: []string{"--force=false", "--ignore-daemonsets=true", "worker-1", "--delete-emptydir-data=true"},
			want: []verdict{skipped, needsForce},
		},
		{name: "force after node", args: []string{"worker-1", "--force"}, want: []verdict{skipped, evictable}},
		{
			name: "all enabled",
			args: []string{"--force", "worker-1", "--delete-emptydir-data", "--ignore-daemonsets"},
			want: []verdict{skipped, evictable},
		},
		{name: "keep emptyDir", args: []string{"worker-1", "--delete-emptydir-data=false"}, want: []verdict{skipped, needsDelete}},
		{
			name: "force and keep emptyDir",
			args: []string{"--delete-emptydir-data=false", "worker-1", "--force"},
			want: []verdict{skipped, needsDelete},
		},
		{
			name: "reject DaemonSet Pods after node",
			args: []string{"worker-1", "--ignore-daemonsets=false"},
			want: []verdict{needsIgnore, needsForce},
		},
		{
			name: "force does not replace ignore-daemonsets",
			args: []string{"--ignore-daemonsets=false", "worker-1", "--force"},
			want: []verdict{needsIgnore, evictable},
		},
		{
			name: "kubectl drain defaults",
			args: []string{"--ignore-daemonsets=false", "--delete-emptydir-data=false", "worker-1"},
			want: []verdict{needsIgnore, needsDelete},
		},
		{
			name: "only force",
			args: []string{"worker-1", "--force", "--ignore-daemonsets=false", "--delete-emptydir-data=false"},
			want: []verdict{needsIgnore, needsDelete},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			table := runReadOnly(t, fake.NewClientset(node, daemonSet, agentPod, debugPod), tt.args)
			want := "NAMESPACE POD RESULT REASON"
			for _, v := range tt.want {
				want += " " + strings.Join([]string{v.Namespace, v.Name, v.Result, v.Reason}, " ")
			}
			if got := strings.Join(strings.Fields(string(table)), " "); got != want {
				t.Errorf("table = %q, want %q", got, want)
			}

			data := runReadOnly(t, fake.NewClientset(node, daemonSet, agentPod, debugPod), append(tt.args, "-o", "json"))
			var report struct{ Pods []verdict }
			if err := json.Unmarshal(data, &report); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(report.Pods, tt.want) {
				t.Errorf("JSON pods = %+v, want %+v", report.Pods, tt.want)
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
		{name: "unknown option", args: []string{"worker-1", "--unknown-flag"}, want: "unknown flag"},
		{name: "invalid force", args: []string{"worker-1", "--force=invalid"}, want: "--force"},
		{name: "invalid ignore-daemonsets", args: []string{"worker-1", "--ignore-daemonsets=invalid"}, want: "--ignore-daemonsets"},
		{name: "invalid delete-emptydir-data", args: []string{"--delete-emptydir-data=invalid", "worker-1"}, want: "--delete-emptydir-data"},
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
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"kubectl drainsim <node>", "--output", "--force", "(default false)",
		"Skip pods managed by an existing DaemonSet (default true)", "Assume deletion of emptyDir data is allowed (default true)",
		"Use --ignore-daemonsets=false --delete-emptydir-data=false to match the kubectl drain defaults.",
	} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("help missing %q: %s", want, stdout.String())
		}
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
