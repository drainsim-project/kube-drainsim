package analyze

import (
	"reflect"
	"testing"

	corev1 "k8s.io/api/core/v1"
)

func TestHasEmptyDir(t *testing.T) {
	emptyDir := corev1.Volume{VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}}
	memory := corev1.Volume{VolumeSource: corev1.VolumeSource{
		EmptyDir: &corev1.EmptyDirVolumeSource{Medium: corev1.StorageMediumMemory},
	}}
	config := corev1.Volume{VolumeSource: corev1.VolumeSource{ConfigMap: &corev1.ConfigMapVolumeSource{}}}
	secret := corev1.Volume{VolumeSource: corev1.VolumeSource{Secret: &corev1.SecretVolumeSource{}}}
	pvc := corev1.Volume{VolumeSource: corev1.VolumeSource{PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{}}}
	host := corev1.Volume{VolumeSource: corev1.VolumeSource{HostPath: &corev1.HostPathVolumeSource{}}}

	tests := []struct {
		name    string
		volumes []corev1.Volume
		want    bool
	}{
		{"볼륨 없음", nil, false},
		{"마운트하지 않은 emptyDir", []corev1.Volume{emptyDir}, true},
		{"Memory 방식", []corev1.Volume{memory}, true},
		{"첫 번째", []corev1.Volume{emptyDir, config, secret}, true},
		{"중간", []corev1.Volume{config, emptyDir, secret}, true},
		{"마지막", []corev1.Volume{config, secret, emptyDir}, true},
		{"다른 볼륨만 사용", []corev1.Volume{config, secret, pvc, host}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pod := newPod("apps", "web")
			pod.Spec.Volumes = tt.volumes
			if got := hasEmptyDir(pod); got != tt.want {
				t.Errorf("hasEmptyDir() = %v, want %v", got, tt.want)
			}
			if got, done := filterEmptyDir(pod, false); done != tt.want || (done && got.Result != NeedsFlag) {
				t.Errorf("filterEmptyDir() = (%+v, %v), want needs-flag = %v", got, done, tt.want)
			}
		})
	}
}

func TestFilterEmptyDir(t *testing.T) {
	tests := []struct {
		phase     corev1.PodPhase
		needsFlag bool
	}{
		{corev1.PodRunning, true},
		{corev1.PodPending, true},
		{corev1.PodSucceeded, false},
		{corev1.PodFailed, false},
	}
	for _, tt := range tests {
		t.Run(string(tt.phase), func(t *testing.T) {
			pod := newPod("apps", "web", withPhase(tt.phase))
			if got, done := filterEmptyDir(pod, false); done || !reflect.DeepEqual(got, Verdict{}) {
				t.Errorf("볼륨 없음: got (%+v, %v), want (Verdict{}, false)", got, done)
			}

			pod.Spec.Volumes = []corev1.Volume{{VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}}}
			if got, done := filterEmptyDir(pod, true); done || !reflect.DeepEqual(got, Verdict{}) {
				t.Errorf("옵션 켜짐: got (%+v, %v), want (Verdict{}, false)", got, done)
			}
			var want Verdict
			if tt.needsFlag {
				want = Verdict{
					Namespace: "apps",
					Name:      "web",
					Result:    NeedsFlag,
					Reason:    "uses emptyDir (--delete-emptydir-data required)",
				}
			}
			if got, done := filterEmptyDir(pod, false); done != tt.needsFlag || !reflect.DeepEqual(got, want) {
				t.Errorf("옵션 꺼짐: got (%+v, %v), want (%+v, %v)", got, done, want, tt.needsFlag)
			}
		})
	}
}
