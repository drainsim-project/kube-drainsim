package collect

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
)

func TestPDBs(t *testing.T) {
	policy := policyv1.AlwaysAllow
	pdb := policyv1.PodDisruptionBudget{
		ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "web-pdb", Generation: 3},
		Spec: policyv1.PodDisruptionBudgetSpec{
			Selector:                   &metav1.LabelSelector{MatchLabels: map[string]string{"app": "web"}},
			UnhealthyPodEvictionPolicy: &policy,
		},
		Status: policyv1.PodDisruptionBudgetStatus{
			ObservedGeneration: 3, DisruptionsAllowed: 1, CurrentHealthy: 3, DesiredHealthy: 2, ExpectedPods: 3,
			DisruptedPods: map[string]metav1.Time{"web-a": metav1.Unix(1, 0)},
			Conditions:    []metav1.Condition{{Type: policyv1.DisruptionAllowedCondition, Status: metav1.ConditionTrue, Reason: "SufficientPods"}},
		},
	}
	other := pdb.DeepCopy()
	other.Namespace = "payment"
	tests := []struct {
		name           string
		namespaces     []string
		empty          bool
		wantNamespaces []string
	}{
		{name: "no pods"},
		{name: "lookup once per namespace", namespaces: []string{"shop", "shop", "payment"}, wantNamespaces: []string{"shop", "payment"}},
		{name: "no PDBs", namespaces: []string{"shop"}, empty: true, wantNamespaces: []string{"shop"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := fake.NewClientset(&pdb, other)
			if tt.empty {
				client = fake.NewClientset()
			}
			var pods []corev1.Pod
			for _, namespace := range tt.namespaces {
				pods = append(pods, corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: namespace}})
			}
			got, err := PDBs(context.Background(), client, pods)
			if err != nil {
				t.Fatal(err)
			}
			var want []policyv1.PodDisruptionBudget
			if !tt.empty {
				for _, namespace := range tt.wantNamespaces {
					item := *pdb.DeepCopy()
					item.Namespace = namespace
					want = append(want, item)
				}
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("got %#v, want %#v", got, want)
			}
			var namespaces []string
			for _, action := range client.Actions() {
				if action.GetVerb() != "list" || action.GetResource() != (schema.GroupVersionResource{Group: "policy", Version: "v1", Resource: "poddisruptionbudgets"}) {
					t.Fatalf("unexpected API action: %#v", action)
				}
				list := action.(ktesting.ListAction)
				if !list.GetListRestrictions().Labels.Empty() || !list.GetListRestrictions().Fields.Empty() {
					t.Fatalf("unexpected list restrictions: %#v", action)
				}
				namespaces = append(namespaces, action.GetNamespace())
			}
			if !reflect.DeepEqual(namespaces, tt.wantNamespaces) {
				t.Fatalf("lookup namespaces: %v, want %v", namespaces, tt.wantNamespaces)
			}
		})
	}
}

func TestPDBsErrors(t *testing.T) {
	forbidden := apierrors.NewForbidden(schema.GroupResource{Group: "policy", Resource: "poddisruptionbudgets"}, "", errors.New("denied"))
	tests := []struct {
		name          string
		failNamespace string
		cause         error
		wantActions   int
	}{
		{name: "forbidden", failNamespace: "shop", cause: forbidden, wantActions: 1},
		{name: "discard partial result", failNamespace: "payment", cause: errors.New("connection failed"), wantActions: 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := fake.NewClientset()
			client.PrependReactor("list", "poddisruptionbudgets", func(action ktesting.Action) (bool, runtime.Object, error) {
				if action.GetNamespace() == tt.failNamespace {
					return true, nil, tt.cause
				}
				return true, &policyv1.PodDisruptionBudgetList{Items: []policyv1.PodDisruptionBudget{{ObjectMeta: metav1.ObjectMeta{Namespace: action.GetNamespace(), Name: "web-pdb"}}}}, nil
			})
			pods := []corev1.Pod{{ObjectMeta: metav1.ObjectMeta{Namespace: "shop"}}, {ObjectMeta: metav1.ObjectMeta{Namespace: "payment"}}}
			got, err := PDBs(context.Background(), client, pods)
			if !errors.Is(err, tt.cause) || !strings.Contains(err.Error(), tt.failNamespace) {
				t.Fatalf("got error %v, want namespace %q and wrapped %v", err, tt.failNamespace, tt.cause)
			}
			if got != nil {
				t.Fatalf("returned partial result: %#v", got)
			}
			if len(client.Actions()) != tt.wantActions {
				t.Fatalf("got %d actions, want %d", len(client.Actions()), tt.wantActions)
			}
		})
	}
}

func TestPDBsEmptyNamespace(t *testing.T) {
	client := fake.NewClientset()
	pods := []corev1.Pod{{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "web-a"}}, {ObjectMeta: metav1.ObjectMeta{Name: "web-b"}}}
	got, err := PDBs(context.Background(), client, pods)
	if err == nil || got != nil || len(client.Actions()) != 0 {
		t.Fatalf("empty namespace must fail before API requests: result=%v, error=%v, actions=%v", got, err, client.Actions())
	}
}
