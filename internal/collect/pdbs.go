package collect

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// PDBs는 대상 Pod가 속한 네임스페이스의 PDB를 조회합니다.
func PDBs(ctx context.Context, client kubernetes.Interface, pods []corev1.Pod) ([]policyv1.PodDisruptionBudget, error) {
	for _, pod := range pods {
		if pod.Namespace == "" {
			return nil, fmt.Errorf("namespace must not be empty for pod %q", pod.Name)
		}
	}
	var result []policyv1.PodDisruptionBudget
	seen := make(map[string]bool)
	for _, pod := range pods {
		if seen[pod.Namespace] {
			continue
		}
		seen[pod.Namespace] = true
		pdbs, err := client.PolicyV1().PodDisruptionBudgets(pod.Namespace).List(ctx, metav1.ListOptions{})
		if err != nil {
			return nil, fmt.Errorf("list PDBs in namespace %q: %w", pod.Namespace, err)
		}
		result = append(result, pdbs.Items...)
	}
	return result, nil
}
