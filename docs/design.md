# 설계와 범위

drainsim이 해결할 문제, 판단 규칙과 결과 형식을 정리합니다. **결정**으로 표시한 내용은 확정된 것이고, 아직 정하지 않은 내용은 [열린 질문](#열린-질문)에 있습니다. 판단 규칙은 Kubernetes v1.34의 eviction API와 `kubectl drain` 구현을 기준으로 합니다.

## 문제

노드 drain은 PodDisruptionBudget(PDB) 때문에 자주 멈춥니다. 다음 예시는 정상 Pod 수가 기대 복제본 수와 같아 퇴거 예산이 0인 상황을 가정합니다.

- replica 1개에 `minAvailable: 1`
- `maxUnavailable: 0`
- `minAvailable: 100%`

`kubectl drain`은 eviction이 허용될 때까지 재시도합니다. `--timeout`을 주지 않으면 끝나지 않고, 주면 timeout으로 실패합니다. 그 뒤에는 어떤 Pod와 PDB가 원인인지 eviction 오류 메시지와 PDB 상태를 직접 찾아봐야 합니다. drainsim은 drain 전에 이 정보를 모아 노드 단위로 설명합니다.

## `kubectl drain --dry-run=server`와의 차이

server dry-run도 eviction API를 거쳐 PDB를 확인하지만, Pod마다 따로 평가하고 PDB 예산 차감을 저장하지 않습니다. 같은 PDB에 묶인 Pod 2개가 한 노드에 있고 `disruptionsAllowed`가 1이면 dry-run은 둘 다 퇴거 가능으로 보여 줍니다. 실제 drain에서는 첫 eviction이 예산을 쓰므로, 예산이 회복될 때까지 두 번째 eviction은 429로 거절됩니다.

dry-run은 거절 여부만 알려 주고, 어떤 PDB의 어떤 값 때문에 거절되는지는 알려 주지 않습니다. drainsim은 그 근거를 보여 줍니다.

## 범위

**결정**

- 한 번에 노드 하나를 분석합니다.
- 클러스터는 조회만 하고, drain, cordon, 설정 변경은 하지 않습니다.
- kubectl 플러그인 `kubectl-drainsim`으로 만들어 `kubectl drainsim <node>`로 실행합니다.
- 분석 옵션의 기본값은 `--force=false`, `--ignore-daemonsets=true`, `--delete-emptydir-data=true`입니다. `kubectl drain`에서는 세 옵션의 기본값이 모두 `false`이므로, 실제 drain에서 `--ignore-daemonsets`나 `--delete-emptydir-data`를 생략할 때는 drainsim에 해당 옵션을 `false`로 지정합니다.
- 분석 시점의 상태로 지금 eviction이 허용되는지와 그 근거만 판단합니다. 예산이 언제 회복될지, drain이 최종적으로 성공할지는 판단하지 않습니다.
- 결과는 기본으로 터미널 표에 출력하고, `-o json`을 지정하면 JSON으로 출력합니다.

**범위 밖**

- 여러 노드의 drain 순서
- 대체 Pod가 스케줄될 수 있는지, 예산이 회복되는 시점, 서비스 가용성

<a name="판단-규칙-제안"></a>

## 판단 규칙

### drain이 건너뛰거나 시작하지 않는 Pod

drainsim은 `kubectl drain`과 같은 순서로 Pod를 거릅니다. 아래 조건 중 처음으로 일치하는 행에서 판정을 확정합니다. 어느 조건에도 해당하지 않으면 eviction 규칙을 적용합니다.

| 조건 | 결과 |
| --- | --- |
| 소유자 DaemonSet이 존재하고 `--ignore-daemonsets=true` | `skipped` |
| 소유자 DaemonSet이 존재하고 `--ignore-daemonsets=false` | `needs-flag` |
| 소유자 DaemonSet이 삭제되었고 `--force=false` | `needs-flag` |
| mirror Pod(static Pod) | `skipped` |
| emptyDir을 사용하고 `--delete-emptydir-data=false` | `needs-flag` |
| 컨트롤러가 없고 `--force=false` | `needs-flag` |

소유자 DaemonSet이 존재하면 `--force`를 켜도 `--ignore-daemonsets`가 필요합니다. 반대로 소유자 DaemonSet이 삭제된 Pod에는 `--ignore-daemonsets`가 영향을 주지 않으며 `--force`만 확인합니다.

`Succeeded`나 `Failed` 상태의 Pod는 DaemonSet, emptyDir, 컨트롤러 검사를 건너뛰고 mirror Pod 여부만 확인합니다. `Pending` 상태의 Pod는 PDB 검사에 앞서 위 필터를 거칩니다.

### eviction과 PDB

퇴거 대상 Pod는 eviction API의 검사 순서를 따릅니다. 오류 상태이거나 판단 근거가 부족하면 drainsim은 `undetermined`로 분류합니다.

1. `Pending`, `Succeeded`, `Failed` 상태의 Pod와 이미 삭제 중인 Pod는 PDB를 확인하지 않고 퇴거됩니다. → `evictable`
2. 같은 네임스페이스에서 selector가 Pod 라벨과 맞는 PDB를 찾습니다. 없으면 → `evictable`, 2개 이상이면 API가 500으로 거절합니다. → `blocked`
3. Ready가 아닌 Pod는 PDB 상태를 검사하기 전에 다음 예외를 확인합니다. 예외에 해당하면 예산을 쓰지 않고 퇴거되고(→ `evictable`), 해당하지 않으면 4번부터 이어서 판단합니다.
   - `unhealthyPodEvictionPolicy`가 `AlwaysAllow`
   - 기본값 `IfHealthyBudget`에서 `currentHealthy >= desiredHealthy`이고 `desiredHealthy > 0`
4. `status.observedGeneration`이 `metadata.generation`보다 작으면 API가 지금은 429로 거절하고, 상태 값으로 예산을 판단할 수 없습니다. → `undetermined`
5. `disruptionsAllowed`가 음수이거나 `status.disruptedPods` 항목이 2,000개를 초과하면 API가 403으로 거절합니다. 공유 예산을 배분할 때도 매 요청 전에 기록 수를 확인합니다. 예산 소진과 한도 초과가 겹치면 한도 초과를 우선합니다. → `undetermined`
6. `DisruptionAllowed` 조건의 reason이 `SyncFailed`이면 PDB 컨트롤러가 동기화에 실패한 상태입니다. 또한 `disruptionsAllowed`가 양수인데 `expectedPods`가 0 이하이거나 예산이 `currentHealthy - desiredHealthy`보다 크면 상태 수치가 모순됩니다. 두 경우 모두 drainsim이 보수적으로 판단하는 조건이며 eviction API의 직접적인 거절 조건은 아닙니다. → `undetermined`
7. 위 검사를 통과하고 `disruptionsAllowed`가 0이면 API가 429로 거절합니다.
   - `desiredHealthy`가 `expectedPods` 이상이면 Pod가 `expectedPods`만큼 정상이어도 예산이 0입니다. → `blocked`
   - 그렇지 않으면 현재 예산이 부족한 상태입니다. → `no-budget`
8. `disruptionsAllowed`가 1 이상이면 eviction마다 1씩 줄어듭니다. 남은 예산으로 승인한 Pod는 `evictable`로 분류하고 해당 PDB의 `disruptedPods`에 이름을 기록합니다. 같은 이름을 갱신해도 예산은 차감하지만 기록 수는 늘지 않습니다. 2,000개에서 새 이름을 추가하면 다음 요청부터 5번 규칙이 적용됩니다. 한도 이내에서 예산을 다 쓰면 이후 요청은 `no-budget`입니다. 앞선 규칙에서 결과가 정해진 Pod는 예산과 기록을 쓰지 않습니다.

실제 drain에 사용할 옵션을 바꿨다면 변경한 조건으로 `kubectl drainsim`을 다시 실행하세요. 예를 들어 컨트롤러가 없는 Ready Pod는 기본 설정에서 `needs-flag`로 분류되어 예산 배분에서 빠집니다. `kubectl drain`에만 `--force`를 추가하면 이 Pod가 같은 PDB의 남은 예산을 먼저 써서 `evictable`로 판단했던 다른 Pod의 퇴거 요청이 거절될 수 있습니다.

`kubectl drain`은 Pod마다 eviction을 동시에 요청하므로 어느 Pod가 먼저 예산을 쓸지는 정해져 있지 않습니다. drainsim은 입력 순서와 관계없이 같은 결과를 내도록 Pod의 네임스페이스와 이름순으로 예산을 배분하고, 결과는 입력한 Pod 순서대로 반환합니다. 이 배분 순서는 실제 eviction 순서를 보장하지 않습니다.

정상 동기화 시 PDB 컨트롤러는 예산을 `currentHealthy - desiredHealthy`로 계산하고, 계산 결과가 0 이하이거나 `expectedPods`가 0 이하이면 0으로 둡니다. eviction 승인 직후에는 예산이 먼저 차감돼 계산값보다 작을 수 있습니다. 롤링 업데이트 중에는 `maxUnavailable: 0`이어도 기대 복제본 2개에 정상 Pod가 3개라면 예산이 1일 수 있습니다. 동기화 실패 때도 예산을 0으로 두므로 숫자만으로 원인을 판단하지 않습니다. 또한 `disruptedPods`에 기록된 기존 Ready Pod는 일시적으로 `currentHealthy`에서 제외됩니다. 삭제되지 않은 Pod의 기록이 만료되면 새 Pod 생성이나 Ready 전환 없이도 다시 계산에 포함되어 예산이 회복될 수 있습니다.

<a name="결과-분류-제안"></a>

## 결과 분류

| 결과 | 의미 |
| --- | --- |
| `evictable` | 지금 eviction이 허용됨 |
| `no-budget` | 현재 PDB 예산이 부족해 eviction이 거절됨 |
| `blocked` | PDB 설정 때문에 eviction이 거절됨. 정상 Pod가 `expectedPods`만큼 있어도 예산이 0이거나, PDB가 2개 이상 걸림 |
| `needs-flag` | 표시한 `kubectl drain` 옵션이 없으면 drain이 Pod를 퇴거하기 전에 중단됨 |
| `skipped` | drain이 건드리지 않음 |
| `undetermined` | PDB 오류 상태이거나 판단할 근거가 부족함 |

판정은 Pod마다 따로 내립니다. `needs-flag`인 Pod가 하나라도 있으면 실제 drain은 `evictable`로 분류된 다른 Pod도 퇴거하지 않고 중단됩니다.

`no-budget`과 `blocked`는 지금 eviction이 거절되는 근거를 설명합니다. 예산이 회복될지, 언제 회복될지, drain이 최종적으로 성공할지는 판단하지 않습니다. `evictable`도 PDB가 막지 않는다는 뜻일 뿐, drain 전체의 성공이나 서비스 가용성을 보장하지 않습니다.

<a name="출력-예시-제안"></a>

## 출력 예시

표와 JSON 출력은 구현되어 있습니다. 아래는 현재 출력 형식의 예시이며, 장기적인 JSON 호환성 정책은 아직 정하지 않았습니다.

```text
$ kubectl drainsim worker-1
NAMESPACE    POD               RESULT        REASON
shop         web-6d4f9c-abcde  evictable     PDB web: disruptionsAllowed=1
shop         web-6d4f9c-fghij  no-budget     PDB web: disruptionsAllowed=1, budget used by web-6d4f9c-abcde
payment      api-0             blocked       PDB api: disruptionsAllowed=0, desiredHealthy=1 >= expectedPods=1
kube-system  kube-proxy-x2k9q  skipped       DaemonSet (--ignore-daemonsets)
ops          debug             needs-flag    no controller (--force)
batch        report-7xk2p      undetermined  PDB report: status.observedGeneration=2 < metadata.generation=3
```

판단 이유에 줄바꿈이나 탭 같은 제어 문자가 있으면 표에는 `\n`, `\t`처럼 표시하고, JSON에는 원래 문자열을 그대로 담습니다. 표준 오류에 쓰는 오류 메시지의 제어 문자도 같은 방식으로 표시합니다. 다만 로그인 플러그인의 설치 안내처럼 Kubernetes API 오류가 아닌 메시지는 줄바꿈과 탭을 유지합니다.

`kubectl drainsim worker-1 -o json`은 대상 노드의 모든 Pod 분석 결과를 출력합니다. 아래 예시는 위 표에서 `payment/api-0` 한 건만 발췌하고, 읽기 쉽도록 줄바꿈과 들여쓰기를 넣었습니다. 실제 CLI는 한 줄 JSON을 출력합니다.

```json
{
  "node": "worker-1",
  "pods": [
    {
      "namespace": "payment",
      "name": "api-0",
      "result": "blocked",
      "pdbs": ["api"],
      "reason": "PDB api: disruptionsAllowed=0, desiredHealthy=1 >= expectedPods=1"
    }
  ]
}
```

## 정확성 기준

- 가장 피할 오류는 `false-safe`입니다. 문제없다고 했는데 실제 drain이 막히는 경우입니다. 근거가 부족하면 `evictable` 대신 `undetermined`로 답합니다.
- 실제 drain과 비교한 결과는 일치, `undetermined`, `false-safe`, `false-blocked`, 기타 불일치로 분류합니다. `false-blocked`는 막힌다고 했는데 실제 drain이 성공한 경우입니다.
- drain timeout만으로 PDB를 원인으로 보지 않습니다. eviction 거절 메시지와 PDB 상태를 같이 확인합니다.
- 사례 하나가 맞았다고 다른 환경에서도 맞다고 보지 않습니다. 비교 결과는 사례마다 PR에 남깁니다.

## 열린 질문

- server dry-run eviction을 보조 근거로 쓸지. 쓰려면 `pods/eviction` 생성 권한이 필요해서 조회 전용 원칙과 부딪힙니다.
- JSON 필드 이름과 형식이 바뀔 때의 호환성 정책
- 여러 노드 분석을 언제 범위에 넣을지

## 참고

- [Kubernetes의 disruption과 PDB](https://kubernetes.io/docs/concepts/workloads/pods/disruptions/)
- [PDB 설정과 비정상 Pod 퇴거 정책](https://kubernetes.io/docs/tasks/run-application/configure-pdb/)
- [API를 이용한 퇴거](https://kubernetes.io/docs/concepts/scheduling-eviction/api-eviction/)
- [kubectl drain](https://kubernetes.io/docs/reference/kubectl/generated/kubectl_drain/)
- 구현(v1.34.11): [eviction API](https://github.com/kubernetes/kubernetes/blob/v1.34.11/pkg/registry/core/pod/storage/eviction.go), [PDB 컨트롤러](https://github.com/kubernetes/kubernetes/blob/v1.34.11/pkg/controller/disruption/disruption.go), [kubectl drain 필터](https://github.com/kubernetes/kubernetes/blob/v1.34.11/staging/src/k8s.io/kubectl/pkg/drain/filters.go)
