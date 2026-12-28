package main

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/yaml"
)

type permission struct{ group, resource, verb string }

// 예제 ClusterRole의 권한이 drainsim의 요청보다 부족하거나 많으면 실패합니다.
// fake client를 사용하므로 실제 API 서버의 권한 검사는 검증하지 않습니다.
func TestClusterRoleMatchesRequests(t *testing.T) {
	client := blockedClient()
	// DaemonSet 조회는 DaemonSet이 소유한 Pod가 있을 때만 발생합니다.
	for _, object := range []runtime.Object{
		&appsv1.DaemonSet{ObjectMeta: metav1.ObjectMeta{Namespace: "ops", Name: "agent"}},
		&corev1.Pod{
			ObjectMeta: metav1.ObjectMeta{Namespace: "ops", Name: "agent-1",
				OwnerReferences: []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "DaemonSet", Name: "agent", Controller: new(true)}}},
			Spec:   corev1.PodSpec{NodeName: "worker-1"},
			Status: corev1.PodStatus{Phase: corev1.PodRunning},
		},
	} {
		if err := client.Tracker().Add(object); err != nil {
			t.Fatal(err)
		}
	}
	runReadOnly(t, client, []string{"worker-1"})

	requested := make(map[permission]bool)
	for _, action := range client.Actions() {
		resource := action.GetResource().Resource
		if subresource := action.GetSubresource(); subresource != "" {
			resource += "/" + subresource
		}
		requested[permission{action.GetResource().Group, resource, action.GetVerb()}] = true
	}
	granted := clusterRolePermissions(t, filepath.Join("..", "..", "docs", "examples", "clusterrole.yaml"))

	for p := range requested {
		if !granted[p] {
			t.Errorf("ClusterRole is missing a requested permission: %+v", p)
		}
	}
	for p := range granted {
		if !requested[p] {
			t.Errorf("ClusterRole grants a permission drainsim does not request: %+v", p)
		}
	}
}

// clusterRolePermissions는 규칙을 API 그룹, 리소스, 동작의 조합으로 펼칩니다.
// 조합으로 나타낼 수 없는 권한이 비교에서 빠지지 않도록 다른 필드나 문서가 있으면 실패합니다.
func clusterRolePermissions(t *testing.T, path string) map[permission]bool {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	reader := yaml.NewYAMLReader(bufio.NewReader(bytes.NewReader(data)))
	document, err := reader.Read()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := reader.Read(); !errors.Is(err, io.EOF) {
		t.Fatalf("%s must contain exactly one YAML document (next read error: %v)", path, err)
	}
	var role rbacv1.ClusterRole
	if err := yaml.UnmarshalStrict(document, &role); err != nil {
		t.Fatal(err)
	}
	if role.APIVersion != rbacv1.SchemeGroupVersion.String() || role.Kind != "ClusterRole" || role.AggregationRule != nil {
		t.Fatalf("%s must be a %s ClusterRole without aggregationRule", path, rbacv1.SchemeGroupVersion)
	}
	permissions := make(map[permission]bool)
	for _, rule := range role.Rules {
		if len(rule.ResourceNames) != 0 || len(rule.NonResourceURLs) != 0 {
			t.Fatalf("resourceNames and nonResourceURLs are not supported: %+v", rule)
		}
		for _, group := range rule.APIGroups {
			for _, resource := range rule.Resources {
				for _, verb := range rule.Verbs {
					permissions[permission{group, resource, verb}] = true
				}
			}
		}
	}
	return permissions
}
