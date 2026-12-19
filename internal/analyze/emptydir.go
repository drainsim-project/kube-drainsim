package analyze

import corev1 "k8s.io/api/core/v1"

// hasEmptyDir는 컨테이너의 마운트 여부와 관계없이 Pod에 선언된 볼륨을 확인합니다.
func hasEmptyDir(pod corev1.Pod) bool {
	for _, volume := range pod.Spec.Volumes {
		if volume.EmptyDir != nil {
			return true
		}
	}
	return false
}

// filterEmptyDir는 종료되지 않은 Pod에 --delete-emptydir-data가 필요할 때만 판정을 확정합니다.
func filterEmptyDir(pod corev1.Pod, deleteEmptyDirData bool) (Verdict, bool) {
	if deleteEmptyDirData || pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed || !hasEmptyDir(pod) {
		return Verdict{}, false
	}
	return Verdict{
		Namespace: pod.Namespace,
		Name:      pod.Name,
		Result:    NeedsFlag,
		Reason:    "uses emptyDir (--delete-emptydir-data required)",
	}, true
}
