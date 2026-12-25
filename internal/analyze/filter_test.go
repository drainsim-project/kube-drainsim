package analyze

import (
	"fmt"
	"reflect"
	"testing"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// TestFilterPod는 --ignore-daemonsets --delete-emptydir-data를 사용하고
// --force는 사용하지 않는 조건에서 분류와 소유자 존재 여부, 검사 순서를 확인합니다.
// API 조회 없이 공통 도우미로 입력을 만듭니다.
func TestFilterPod(t *testing.T) {
	owner := appsv1.DaemonSet{ObjectMeta: metav1.ObjectMeta{Namespace: "kube-system", Name: "agent"}}
	tests := []struct {
		name       string
		pod        corev1.Pod
		daemonSets []appsv1.DaemonSet
		want       Verdict
		wantDone   bool
	}{
		{
			name:       "apps/v1 DaemonSet Pod는 건너뜀",
			daemonSets: []appsv1.DaemonSet{owner},
			pod: newPod("kube-system", "agent-pod",
				withController("apps/v1", "DaemonSet", "agent")),
			want:     Verdict{Namespace: "kube-system", Name: "agent-pod", Result: Skipped, Reason: "DaemonSet (--ignore-daemonsets)"},
			wantDone: true,
		},
		{
			name: "mirror Pod는 건너뜀",
			pod: newPod("kube-system", "static",
				withOwner("v1", "Node", "worker-1"), withMirrorAnnotation()),
			want:     Verdict{Namespace: "kube-system", Name: "static", Result: Skipped, Reason: "mirror Pod"},
			wantDone: true,
		},
		{
			name:     "컨트롤러 없는 Pod는 force 필요",
			pod:      newPod("ops", "debug"),
			want:     Verdict{Namespace: "ops", Name: "debug", Result: NeedsFlag, Reason: "no controller (--force)"},
			wantDone: true,
		},
		{
			name:       "동명 DaemonSet이 있어도 ReplicaSet Pod는 다음 검사로 넘김",
			daemonSets: []appsv1.DaemonSet{owner},
			pod: newPod("kube-system", "replica-pod",
				withController("apps/v1", "ReplicaSet", "agent")),
		},
		{
			name:     "ownerReferences 없는 mirror Pod도 컨트롤러 검사 전에 건너뜀",
			pod:      newPod("kube-system", "static-orphan", withMirrorAnnotation()),
			want:     Verdict{Namespace: "kube-system", Name: "static-orphan", Result: Skipped, Reason: "mirror Pod"},
			wantDone: true,
		},
		{
			name: "controller 표시 없는 소유자 참조만 있으면 force 필요",
			pod: newPod("ops", "owned",
				withOwner("apps/v1", "ReplicaSet", "owned")),
			want:     Verdict{Namespace: "ops", Name: "owned", Result: NeedsFlag, Reason: "no controller (--force)"},
			wantDone: true,
		},
		{
			name:       "동명 DaemonSet이 있어도 다른 API 그룹이면 다음 검사로 넘김",
			daemonSets: []appsv1.DaemonSet{owner},
			pod: newPod("kube-system", "custom-agent",
				withController("apps.kruise.io/v1alpha1", "DaemonSet", "agent")),
		},
		{
			name: "Failed DaemonSet Pod는 다음 검사로 넘김",
			pod: newPod("kube-system", "failed-agent",
				withController("apps/v1", "DaemonSet", "agent"), withPhase(corev1.PodFailed)),
		},
		{
			name: "Succeeded 상태의 컨트롤러 없는 Pod는 다음 검사로 넘김",
			pod:  newPod("batch", "report", withPhase(corev1.PodSucceeded)),
		},
		{
			name: "Succeeded mirror Pod도 건너뜀",
			pod: newPod("kube-system", "finished-static",
				withMirrorAnnotation(), withPhase(corev1.PodSucceeded)),
			want:     Verdict{Namespace: "kube-system", Name: "finished-static", Result: Skipped, Reason: "mirror Pod"},
			wantDone: true,
		},
		{
			name:       "DaemonSet과 mirror 조건이 겹치면 DaemonSet 이유가 우선",
			daemonSets: []appsv1.DaemonSet{owner},
			pod: newPod("kube-system", "both",
				withController("apps/v1", "DaemonSet", "agent"), withMirrorAnnotation()),
			want:     Verdict{Namespace: "kube-system", Name: "both", Result: Skipped, Reason: "DaemonSet (--ignore-daemonsets)"},
			wantDone: true,
		},
		{
			name:     "소유자 없는 DaemonSet Pod는 force 필요",
			pod:      newPod("kube-system", "agent-pod", withController("apps/v1", "DaemonSet", "agent")),
			want:     Verdict{Namespace: "kube-system", Name: "agent-pod", Result: NeedsFlag, Reason: "DaemonSet kube-system/agent not found (--force required)"},
			wantDone: true,
		},
		{
			name:       "다른 namespace의 동명 DaemonSet은 소유자가 아님",
			daemonSets: []appsv1.DaemonSet{{ObjectMeta: metav1.ObjectMeta{Namespace: "other", Name: "agent"}}},
			pod:        newPod("kube-system", "agent-pod", withController("apps/v1", "DaemonSet", "agent")),
			want:       Verdict{Namespace: "kube-system", Name: "agent-pod", Result: NeedsFlag, Reason: "DaemonSet kube-system/agent not found (--force required)"},
			wantDone:   true,
		},
		{
			name:       "같은 namespace의 다른 이름은 소유자가 아님",
			daemonSets: []appsv1.DaemonSet{{ObjectMeta: metav1.ObjectMeta{Namespace: "kube-system", Name: "other"}}},
			pod:        newPod("kube-system", "agent-pod", withController("apps/v1", "DaemonSet", "agent")),
			want:       Verdict{Namespace: "kube-system", Name: "agent-pod", Result: NeedsFlag, Reason: "DaemonSet kube-system/agent not found (--force required)"},
			wantDone:   true,
		},
		{
			name:     "소유자가 없고 mirror 조건도 겹치면 DaemonSet 오류가 우선",
			pod:      newPod("kube-system", "agent-pod", withController("apps/v1", "DaemonSet", "agent"), withMirrorAnnotation()),
			want:     Verdict{Namespace: "kube-system", Name: "agent-pod", Result: NeedsFlag, Reason: "DaemonSet kube-system/agent not found (--force required)"},
			wantDone: true,
		},
		{
			name: "Succeeded DaemonSet Pod는 소유자가 없어도 다음 검사로 넘김",
			pod:  newPod("kube-system", "finished-agent", withController("apps/v1", "DaemonSet", "agent"), withPhase(corev1.PodSucceeded)),
		},
		{
			name:       "Succeeded DaemonSet Pod는 소유자가 있어도 다음 검사로 넘김",
			daemonSets: []appsv1.DaemonSet{owner},
			pod:        newPod("kube-system", "finished-agent", withController("apps/v1", "DaemonSet", "agent"), withPhase(corev1.PodSucceeded)),
		},
		{
			name:       "Failed DaemonSet Pod는 소유자가 있어도 다음 검사로 넘김",
			daemonSets: []appsv1.DaemonSet{owner},
			pod:        newPod("kube-system", "finished-agent", withController("apps/v1", "DaemonSet", "agent"), withPhase(corev1.PodFailed)),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, done := filterPod(tt.pod, Snapshot{DaemonSets: tt.daemonSets}, DrainOptions{IgnoreDaemonSets: true, DeleteEmptyDirData: true})
			if done != tt.wantDone {
				t.Errorf("filterPod() done = %t, want %t", done, tt.wantDone)
			}
			// 미확정 결과도 비교하여 다음 검사로 넘기는 경우를 evictable과 구분합니다.
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("filterPod() verdict = %#v, want %#v", got, tt.want)
			}
		})
	}
}

func TestFilterPodDrainOptions(t *testing.T) {
	daemonSet := withController("apps/v1", "DaemonSet", "agent")
	owner := appsv1.DaemonSet{ObjectMeta: metav1.ObjectMeta{Namespace: "ops", Name: "agent"}}
	tests := []struct {
		name       string
		pod        corev1.Pod
		daemonSets []appsv1.DaemonSet
		opts       DrainOptions
		result     Result
		reason     string
	}{
		{
			name:   "옵션이 모두 꺼지면 컨트롤러 유무보다 emptyDir 검사가 우선",
			pod:    newPod("ops", "debug"),
			result: NeedsFlag, reason: "uses emptyDir (--delete-emptydir-data required)",
		},
		{
			name: "emptyDir을 허용해도 컨트롤러가 없으면 Force 필요",
			pod:  newPod("ops", "debug"), opts: DrainOptions{DeleteEmptyDirData: true},
			result: NeedsFlag, reason: "no controller (--force)",
		},
		{
			name: "삭제된 DaemonSet을 Force로 통과해도 mirror 검사가 emptyDir보다 우선",
			pod:  newPod("ops", "mirror", daemonSet, withMirrorAnnotation()), opts: DrainOptions{Force: true},
			result: Skipped, reason: "mirror Pod",
		},
		{
			name: "삭제된 DaemonSet을 Force로 통과하면 emptyDir 검사 진행",
			pod:  newPod("ops", "orphan", daemonSet), opts: DrainOptions{Force: true},
			result: NeedsFlag, reason: "uses emptyDir (--delete-emptydir-data required)",
		},
		{
			name: "소유자가 있는 DaemonSet Pod는 Force가 켜져도 emptyDir 검사 전에 건너뜀",
			pod:  newPod("ops", "agent", daemonSet), daemonSets: []appsv1.DaemonSet{owner},
			opts: DrainOptions{IgnoreDaemonSets: true, Force: true}, result: Skipped, reason: "DaemonSet (--ignore-daemonsets)",
		},
		{
			name: "IgnoreDaemonSets가 꺼지면 소유자가 있는 DaemonSet Pod는 emptyDir 검사 전에 확정",
			pod:  newPod("ops", "agent", daemonSet), daemonSets: []appsv1.DaemonSet{owner},
			result: NeedsFlag, reason: "managed by DaemonSet ops/agent (--ignore-daemonsets required)",
		},
		{
			name: "IgnoreDaemonSets가 꺼지면 mirror 조건이 겹쳐도 DaemonSet 이유가 우선",
			pod:  newPod("ops", "agent", daemonSet, withMirrorAnnotation()), daemonSets: []appsv1.DaemonSet{owner},
			opts:   DrainOptions{Force: true, DeleteEmptyDirData: true},
			result: NeedsFlag, reason: "managed by DaemonSet ops/agent (--ignore-daemonsets required)",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pod := tt.pod
			pod.Spec.Volumes = []corev1.Volume{{VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}}}
			got, done := filterPod(pod, Snapshot{DaemonSets: tt.daemonSets}, tt.opts)
			want := Verdict{Namespace: pod.Namespace, Name: pod.Name, Result: tt.result, Reason: tt.reason}
			if !done || !reflect.DeepEqual(got, want) {
				t.Errorf("filterPod() = (%#v, %t), want (%#v, true)", got, done, want)
			}
		})
	}
}

// TestDaemonSetFilterOptions는 소유자 DaemonSet의 존재 여부와 Pod 상태마다 IgnoreDaemonSets와 Force의
// 네 가지 조합을 확인합니다. 결과가 빈 값이면 판정을 확정하지 않고 다음 검사로 넘기는 경우입니다.
func TestDaemonSetFilterOptions(t *testing.T) {
	type outcome struct {
		result Result
		reason string
	}
	var (
		next        outcome
		skipped     = outcome{Skipped, "DaemonSet (--ignore-daemonsets)"}
		needsIgnore = outcome{NeedsFlag, "managed by DaemonSet ops/agent (--ignore-daemonsets required)"}
		needsForce  = outcome{NeedsFlag, "DaemonSet ops/agent not found (--force required)"}
	)
	daemonSet := withController("apps/v1", "DaemonSet", "agent")
	owner := []appsv1.DaemonSet{{ObjectMeta: metav1.ObjectMeta{Namespace: "ops", Name: "agent"}}}
	tests := []struct {
		name       string
		pod        corev1.Pod
		daemonSets []appsv1.DaemonSet
		// ignore와 noIgnore는 IgnoreDaemonSets가 켜진 경우와 꺼진 경우이고, Force는 접미사로 구분합니다.
		ignore, ignoreForce, noIgnore, noIgnoreForce outcome
	}{
		{
			name: "소유자가 있는 Running Pod", pod: newPod("ops", "pod", daemonSet), daemonSets: owner,
			ignore: skipped, ignoreForce: skipped, noIgnore: needsIgnore, noIgnoreForce: needsIgnore,
		},
		{
			name: "소유자가 있는 Pending Pod", pod: newPod("ops", "pod", daemonSet, withPhase(corev1.PodPending)), daemonSets: owner,
			ignore: skipped, ignoreForce: skipped, noIgnore: needsIgnore, noIgnoreForce: needsIgnore,
		},
		{
			name: "소유자가 삭제된 Pod", pod: newPod("ops", "pod", daemonSet),
			ignore: needsForce, ignoreForce: next, noIgnore: needsForce, noIgnoreForce: next,
		},
		{
			name: "다른 namespace에만 동명 DaemonSet이 있는 Pod", pod: newPod("ops", "pod", daemonSet),
			daemonSets: []appsv1.DaemonSet{{ObjectMeta: metav1.ObjectMeta{Namespace: "other", Name: "agent"}}},
			ignore:     needsForce, ignoreForce: next, noIgnore: needsForce, noIgnoreForce: next,
		},
		{
			name: "같은 namespace에 다른 이름의 DaemonSet만 있는 Pod", pod: newPod("ops", "pod", daemonSet),
			daemonSets: []appsv1.DaemonSet{{ObjectMeta: metav1.ObjectMeta{Namespace: "ops", Name: "other"}}},
			ignore:     needsForce, ignoreForce: next, noIgnore: needsForce, noIgnoreForce: next,
		},
		{
			name: "다른 API 그룹의 DaemonSet Pod", pod: newPod("ops", "pod", withController("custom/v1", "DaemonSet", "agent")), daemonSets: owner,
			ignore: next, ignoreForce: next, noIgnore: next, noIgnoreForce: next,
		},
		{
			name: "소유자가 있는 Succeeded Pod", pod: newPod("ops", "pod", daemonSet, withPhase(corev1.PodSucceeded)), daemonSets: owner,
			ignore: next, ignoreForce: next, noIgnore: next, noIgnoreForce: next,
		},
		{
			name: "소유자가 있는 Failed Pod", pod: newPod("ops", "pod", daemonSet, withPhase(corev1.PodFailed)), daemonSets: owner,
			ignore: next, ignoreForce: next, noIgnore: next, noIgnoreForce: next,
		},
		{
			name: "동명 DaemonSet이 있는 ReplicaSet Pod", pod: newPod("ops", "pod", withController("apps/v1", "ReplicaSet", "agent")), daemonSets: owner,
			ignore: next, ignoreForce: next, noIgnore: next, noIgnoreForce: next,
		},
		{
			name: "컨트롤러 없는 Pod", pod: newPod("ops", "pod"), daemonSets: owner,
			ignore: next, ignoreForce: next, noIgnore: next, noIgnoreForce: next,
		},
	}
	for _, tt := range tests {
		for _, c := range []struct {
			opts DrainOptions
			want outcome
		}{
			{DrainOptions{IgnoreDaemonSets: true}, tt.ignore},
			{DrainOptions{IgnoreDaemonSets: true, Force: true}, tt.ignoreForce},
			{DrainOptions{}, tt.noIgnore},
			{DrainOptions{Force: true}, tt.noIgnoreForce},
		} {
			t.Run(fmt.Sprintf("%s/ignore=%t/force=%t", tt.name, c.opts.IgnoreDaemonSets, c.opts.Force), func(t *testing.T) {
				var want Verdict
				wantDone := c.want != next
				if wantDone {
					want = Verdict{Namespace: "ops", Name: "pod", Result: c.want.result, Reason: c.want.reason}
				}
				got, done := filterDaemonSet(tt.pod, Snapshot{DaemonSets: tt.daemonSets}, c.opts)
				if done != wantDone || !reflect.DeepEqual(got, want) {
					t.Errorf("filterDaemonSet() = (%#v, %t), want (%#v, %t)", got, done, want, wantDone)
				}
			})
		}
	}
}

// TestForceFilters는 --ignore-daemonsets를 사용하는 조건에서 kubectl v1.34.11의 drain 필터를 기준으로
// Force에 따른 단계별 확정 여부를 확인합니다. 미확정은 eviction 허용 판정이 아닙니다.
func TestForceFilters(t *testing.T) {
	owner := appsv1.DaemonSet{ObjectMeta: metav1.ObjectMeta{Namespace: "ops", Name: "agent"}}
	tests := []struct {
		name       string
		pod        corev1.Pod
		daemonSets []appsv1.DaemonSet
		daemonSet  bool
		result     Result
		reason     string
	}{
		{
			name: "컨트롤러 없음", pod: newPod("ops", "pod"),
			result: NeedsFlag, reason: "no controller (--force)",
		},
		{
			name: "controller 표시 없는 소유자", pod: newPod("ops", "pod", withOwner("apps/v1", "ReplicaSet", "agent")),
			result: NeedsFlag, reason: "no controller (--force)",
		},
		{
			name: "컨트롤러 있음", pod: newPod("ops", "pod", withController("apps/v1", "ReplicaSet", "agent")),
		},
		{
			name: "DaemonSet 없음", pod: newPod("ops", "pod", withController("apps/v1", "DaemonSet", "agent")), daemonSet: true,
			result: NeedsFlag, reason: "DaemonSet ops/agent not found (--force required)",
		},
		{
			name: "DaemonSet 없음과 mirror 중복", pod: newPod("ops", "pod", withController("apps/v1", "DaemonSet", "agent"), withMirrorAnnotation()), daemonSet: true,
			result: NeedsFlag, reason: "DaemonSet ops/agent not found (--force required)",
		},
		{
			name: "다른 namespace의 DaemonSet", pod: newPod("other", "pod", withController("apps/v1", "DaemonSet", "agent")), daemonSet: true,
			daemonSets: []appsv1.DaemonSet{owner}, result: NeedsFlag, reason: "DaemonSet other/agent not found (--force required)",
		},
		{
			name: "다른 이름의 DaemonSet", pod: newPod("ops", "pod", withController("apps/v1", "DaemonSet", "other")), daemonSet: true,
			daemonSets: []appsv1.DaemonSet{owner}, result: NeedsFlag, reason: "DaemonSet ops/other not found (--force required)",
		},
		{
			name: "DaemonSet 있음", pod: newPod("ops", "pod", withController("apps/v1", "DaemonSet", "agent")), daemonSet: true,
			daemonSets: []appsv1.DaemonSet{owner}, result: Skipped, reason: "DaemonSet (--ignore-daemonsets)",
		},
		{
			name: "다른 API 그룹의 DaemonSet", pod: newPod("ops", "pod", withController("custom/v1", "DaemonSet", "agent")), daemonSet: true,
			daemonSets: []appsv1.DaemonSet{owner},
		},
	}
	for _, phase := range []corev1.PodPhase{corev1.PodRunning, corev1.PodSucceeded, corev1.PodFailed} {
		for _, force := range []bool{false, true} {
			for _, tt := range tests {
				t.Run(fmt.Sprintf("%s/%s/force=%t", tt.name, phase, force), func(t *testing.T) {
					pod := tt.pod.DeepCopy()
					withPhase(phase)(pod)
					var got Verdict
					var done bool
					if tt.daemonSet {
						got, done = filterDaemonSet(*pod, Snapshot{DaemonSets: tt.daemonSets}, DrainOptions{IgnoreDaemonSets: true, Force: force})
					} else {
						got, done = filterUnreplicated(*pod, force)
					}
					want := Verdict{}
					wantDone := phase == corev1.PodRunning && (tt.result == Skipped || (tt.result == NeedsFlag && !force))
					if wantDone {
						want = Verdict{Namespace: pod.Namespace, Name: pod.Name, Result: tt.result, Reason: tt.reason}
					}
					if done != wantDone || !reflect.DeepEqual(got, want) {
						t.Errorf("filter(force=%t) = (%#v, %t), want (%#v, %t)", force, got, done, want, wantDone)
					}
				})
			}
		}
	}
}
