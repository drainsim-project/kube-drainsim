package analyze

import (
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func filterPod(pod corev1.Pod, s Snapshot) (Verdict, bool) {
	// kubectl처럼 DaemonSet, mirror Pod, 컨트롤러 없음 순서로 검사합니다.
	// drain 옵션은 CLI 연결 전까지 기존 기본값을 유지합니다.
	if v, done := filterDaemonSet(pod, s, false); done {
		return v, true
	}
	if _, mirror := pod.Annotations[corev1.MirrorPodAnnotationKey]; mirror {
		return Verdict{Namespace: pod.Namespace, Name: pod.Name, Result: Skipped, Reason: "mirror Pod"}, true
	}
	return filterUnreplicated(pod, false)
}

func filterDaemonSet(pod corev1.Pod, s Snapshot, force bool) (Verdict, bool) {
	controller := metav1.GetControllerOf(&pod)
	finished := pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed
	v := Verdict{Namespace: pod.Namespace, Name: pod.Name}
	if !finished && controller != nil &&
		controller.Kind == "DaemonSet" && controller.APIVersion == appsv1.SchemeGroupVersion.String() {
		// kubectl과 같이 UID가 아닌 namespace와 소유자 이름으로 존재 여부를 확인합니다.
		for _, ds := range s.DaemonSets {
			if ds.Namespace == pod.Namespace && ds.Name == controller.Name {
				v.Result = Skipped
				v.Reason = "DaemonSet (--ignore-daemonsets)"
				return v, true
			}
		}
		if force {
			return Verdict{}, false
		}
		v.Result = NeedsFlag
		v.Reason = "DaemonSet " + pod.Namespace + "/" + controller.Name + " not found (--force required)"
		return v, true
	}
	return Verdict{}, false
}

func filterUnreplicated(pod corev1.Pod, force bool) (Verdict, bool) {
	finished := pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed
	if !finished && metav1.GetControllerOf(&pod) == nil && !force {
		return Verdict{Namespace: pod.Namespace, Name: pod.Name, Result: NeedsFlag, Reason: "no controller (--force)"}, true
	}
	return Verdict{}, false
}
