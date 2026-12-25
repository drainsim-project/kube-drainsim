package analyze

import (
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func filterPod(pod corev1.Pod, s Snapshot, opts DrainOptions) (Verdict, bool) {
	// kubectl과 같은 순서로 검사해 여러 조건이 겹치면 먼저 확정된 이유를 표시합니다.
	if v, done := filterDaemonSet(pod, s, opts); done {
		return v, true
	}
	if _, mirror := pod.Annotations[corev1.MirrorPodAnnotationKey]; mirror {
		return Verdict{Namespace: pod.Namespace, Name: pod.Name, Result: Skipped, Reason: "mirror Pod"}, true
	}
	if v, done := filterEmptyDir(pod, opts.DeleteEmptyDirData); done {
		return v, true
	}
	return filterUnreplicated(pod, opts.Force)
}

func filterDaemonSet(pod corev1.Pod, s Snapshot, opts DrainOptions) (Verdict, bool) {
	controller := metav1.GetControllerOf(&pod)
	finished := pod.Status.Phase == corev1.PodSucceeded || pod.Status.Phase == corev1.PodFailed
	v := Verdict{Namespace: pod.Namespace, Name: pod.Name}
	if !finished && controller != nil &&
		controller.Kind == "DaemonSet" && controller.APIVersion == appsv1.SchemeGroupVersion.String() {
		// kubectl과 같이 UID가 아닌 namespace와 소유자 이름으로 존재 여부를 확인합니다.
		for _, ds := range s.DaemonSets {
			if ds.Namespace == pod.Namespace && ds.Name == controller.Name {
				// 소유자가 존재하면 Force를 켜도 --ignore-daemonsets가 필요합니다.
				if !opts.IgnoreDaemonSets {
					v.Result = NeedsFlag
					v.Reason = "managed by DaemonSet " + pod.Namespace + "/" + controller.Name + " (--ignore-daemonsets required)"
					return v, true
				}
				v.Result = Skipped
				v.Reason = "DaemonSet (--ignore-daemonsets)"
				return v, true
			}
		}
		if opts.Force {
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
