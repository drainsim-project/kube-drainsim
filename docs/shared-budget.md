# 공유 PDB 예산 비교

같은 노드의 Ready Pod 두 개가 PDB 예산 하나를 공유하는 상황에서, drainsim의 분석을 실제 eviction과 비교합니다. 예산 소진과 대체 Pod의 Ready 이후 예산 회복을 각각 확인합니다. 여러 노드의 drain 순서, 회복 시간 예측, 서비스 가용성, 분석 로직 변경과 검증 자동화는 범위에 포함하지 않습니다.

## 준비

재현 기준은 kind `v0.33.0`, Kubernetes `v1.34.11`, kubectl `v1.34.x`입니다. 저장소 루트에서 [로컬 Kubernetes 검증](local-cluster.md)의 **준비와 클러스터 생성까지만** 진행합니다. PATH를 설정한 같은 터미널에서 `kubectl drainsim --help`가 성공하는지 클러스터 생성 전에 확인합니다. 새 터미널이면 해당 문서의 셸별 PATH 설정을 다시 적용합니다.

기존 단일 replica 사례의 `차단 조건 준비`부터는 진행하지 않습니다. 이미 다른 사례를 실행했다면 [정리](local-cluster.md#정리와-재실행)한 뒤 새 클러스터로 시작합니다. 이후 명령은 전용 kubeconfig를 만든 같은 터미널에서 실행하며 Bash와 PowerShell에서 동일합니다. 예상하지 않은 오류나 상태가 나오면 다음 단계로 넘어가지 않습니다.

환경과 기준 커밋을 기록합니다.

```sh
kind version
kubectl version --client
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local version
git rev-parse HEAD
```

## 공유 예산 준비

[shared-budget.yaml](examples/shared-budget.yaml)은 `drainsim-lab` namespace, replica 2인 Deployment `shared-budget-demo`, 두 Pod를 선택하는 정수 `minAvailable: 1` PDB를 만듭니다. `pause` 컨테이너로 퇴거와 배치만 관찰합니다.

```sh
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local cordon drainsim-local-worker2
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local apply -f docs/examples/shared-budget.yaml
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local -n drainsim-lab rollout status deployment/shared-budget-demo --timeout=120s
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local -n drainsim-lab get pods -l app.kubernetes.io/name=shared-budget-demo -o wide
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local get nodes
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local -n drainsim-lab get pdb shared-budget-demo -o yaml
```

두 Pod 모두 `drainsim-local-worker`에 있고 `1/1` Ready이며 삭제 중이 아닌지 확인합니다. 기존 이름 두 개를 기록해 이후 삭제 여부와 대체 Pod를 구분합니다. `worker2`는 SchedulingDisabled여야 합니다. control-plane의 기본 스케줄링 금지 taint를 제거하거나, 워크로드에 이를 허용하는 toleration을 추가하지 않습니다. Deployment는 nodeName, nodeSelector, 필수 Pod anti-affinity를 지정하지 않아야 두 Pod가 함께 배치되고 나중에 다른 worker로 옮겨 갈 수 있습니다.

PDB의 `metadata.generation`과 `status.observedGeneration`이 같고 다음 값인지 확인합니다. 컨트롤러 반영 전이면 조회를 반복합니다. generation 일치만으로 아래 수치까지 반영되었다고 판단하지 않습니다.

| 필드 | 기대 값 |
| --- | --- |
| expectedPods | 2 |
| currentHealthy | 2 |
| desiredHealthy | 1 |
| disruptionsAllowed | 1 |

## 최초 분석

실제 drain 전에 표와 JSON 결과를 각각 기록합니다.

```sh
kubectl drainsim drainsim-local-worker --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local
kubectl drainsim drainsim-local-worker --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local -o json
```

`drainsim-lab`의 두 Pod 중 이름순으로 앞선 하나는 `evictable`, 나머지는 `no-budget`이어야 합니다. 후자의 이유에 `disruptionsAllowed=1, budget used by <먼저 예산을 사용한 Pod 이름>`이 표시되는지 확인합니다. kind의 DaemonSet Pod는 `skipped`이며 비교 대상 두 Pod와 구분합니다. 표와 JSON의 판정과 이유가 같고 종료 코드가 각각 0인지 확인합니다.

현재 drainsim은 `--ignore-daemonsets`를 항상 켠 상태로 가정하므로 분석 명령에는 이 옵션을 전달하지 않습니다. 실제 drain에는 명시합니다. 해당 옵션을 입력받는 버전에서도 기본값 `true`로 같은 조건을 사용합니다.

## 첫 번째 drain: 예산 소진

`worker2`는 계속 cordon 상태로 유지합니다. drain이 대상 worker도 cordon하므로 첫 eviction의 대체 Pod는 Pending에 머물고 예산이 회복되지 않아야 합니다.

```sh
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local drain drainsim-local-worker --ignore-daemonsets --delete-emptydir-data --timeout=30s
```

종료 직후 다른 명령보다 먼저 종료 코드를 기록합니다. 이후 drainsim 명령도 같은 방법으로 각각 확인합니다.

Bash:

```bash
echo $?
```

PowerShell:

```powershell
$LASTEXITCODE
```

첫 drain은 0이 아닌 종료 코드가 예상됩니다. 전체 출력에서 승인된 eviction과 PDB 위반 거절 메시지를 기록합니다. 예를 들어 `Cannot evict pod as it would violate the pod's disruption budget` 같은 메시지가 나오는지 확인합니다. timeout만으로 PDB 부족을 단정하지 않습니다.

```sh
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local -n drainsim-lab get pods -l app.kubernetes.io/name=shared-budget-demo -o wide
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local -n drainsim-lab get pdb shared-budget-demo -o yaml
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local get nodes
```

기존 Pod 두 개 중 정확히 하나가 삭제되고 나머지 하나는 대상 worker에 Ready로 남아 있어야 합니다. 새 이름의 대체 Pod 하나는 Pending이고 노드가 할당되지 않아야 합니다. 필요하면 다음으로 Pending 원인도 확인합니다.

```sh
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local -n drainsim-lab describe pods -l app.kubernetes.io/name=shared-budget-demo
```

PDB 갱신을 기다려 generation이 일치하고 `expectedPods=2`, `currentHealthy=1`, `desiredHealthy=1`, `disruptionsAllowed=0`인지 확인합니다. eviction 승인 직후에는 API 서버가 예산을 먼저 차감하고 `disruptedPods`를 기록하므로 수치가 일시적으로 다를 수 있습니다. 안정된 값까지 재조회하고, 예상 상태가 되지 않으면 실제 값과 조건을 기록합니다.

```sh
kubectl drainsim drainsim-local-worker --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local
kubectl drainsim drainsim-local-worker --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local -o json
```

남은 기존 Pod는 `no-budget`이고 이유는 `disruptionsAllowed=0, desiredHealthy=1 < expectedPods=2`여야 합니다. 노드가 할당되지 않은 Pending Pod는 대상 노드 분석에 포함되지 않습니다. 표와 JSON, 종료 코드 0을 기록합니다.

## 예산 회복

첫 drain 프로세스가 종료된 후에만 worker2를 엽니다. 대상 worker는 cordon 상태로 둡니다.

```sh
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local uncordon drainsim-local-worker2
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local -n drainsim-lab rollout status deployment/shared-budget-demo --timeout=120s
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local -n drainsim-lab get pods -l app.kubernetes.io/name=shared-budget-demo -o wide
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local -n drainsim-lab get pdb shared-budget-demo -o yaml
```

대체 Pod가 `drainsim-local-worker2`에서 `1/1` Ready인지 확인합니다. rollout 성공과 PDB 예산 회복은 별개입니다. PDB를 다시 조회해 generation 일치와 `expectedPods=2`, `currentHealthy=2`, `desiredHealthy=1`, `disruptionsAllowed=1`을 확인한 뒤 분석합니다.

```sh
kubectl drainsim drainsim-local-worker --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local
kubectl drainsim drainsim-local-worker --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local -o json
```

대상 worker에 남은 기존 Pod가 `evictable`로 바뀌는지, 표와 JSON의 판정과 이유가 같은지, 종료 코드가 각각 0인지 기록합니다.

## 두 번째 drain

```sh
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local drain drainsim-local-worker --ignore-daemonsets --delete-emptydir-data --timeout=120s
```

종료 직후 앞의 셸별 명령으로 종료 코드가 0인지 기록합니다. 남은 기존 Pod의 eviction 승인과 drain 성공 메시지를 기록하고, 그 다음 대체 Pod의 Ready를 별도로 확인합니다.

```sh
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local -n drainsim-lab rollout status deployment/shared-budget-demo --timeout=120s
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local -n drainsim-lab get pods -l app.kubernetes.io/name=shared-budget-demo -o wide
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local -n drainsim-lab get pdb shared-budget-demo -o yaml
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local get pods --all-namespaces --field-selector spec.nodeName=drainsim-local-worker -o wide
```

최초 기존 Pod 두 개가 모두 사라지고, 대체 Pod 두 개가 worker2에서 Ready인지 확인합니다. 대상 worker에는 실습 Deployment Pod가 없어야 하며 DaemonSet Pod는 남을 수 있습니다. 최종 PDB는 generation이 일치하고 `expectedPods=2`, `currentHealthy=2`, `desiredHealthy=1`, `disruptionsAllowed=1`로 돌아오는지 확인합니다. drain 성공 자체는 대체 Pod의 Ready를 보장하지 않습니다.

## 비교와 결과 기록

kubectl drain은 Pod마다 eviction을 동시에 요청합니다. drainsim의 이름순 배분과 실제 먼저 승인된 Pod 이름이 달라도, **예산 회복 전 승인된 eviction 수**와 최초 `evictable` 수가 모두 1이면 공유 예산 관점에서 일치입니다. Pending 대체 Pod, 거절된 기존 Pod와 PDB 상태도 함께 확인합니다.

[정확성 기준](design.md#정확성-기준)에 따라 일치, `undetermined`, `false-safe`, `false-blocked`, 기타 불일치로 분류합니다. 분석 시점의 예산이 회복된 뒤 두 번째 drain이 성공한 것을 최초 `no-budget`의 `false-blocked`로 분류하지 않습니다. 각 시점에서 분석과 실제 상태를 맞춰 비교합니다. 불일치 시 도구 버전, manifest, 옵션, Pod 이름·배치·Ready·삭제 상태, PDB 전체 상태와 분석 결과, drain 출력 및 재현 순서를 남깁니다.

PR 검증 항목에는 기대값을 관찰값으로 대신 쓰지 말고 실제 결과를 기록합니다.

| 단계 | 기록할 내용 | 기대 결과 |
| --- | --- | --- |
| 초기 | 두 Pod 이름·배치·Ready, PDB 세대와 네 수치, 표·JSON 및 종료 코드 | 같은 worker의 Ready 2개, 예산 1, evictable 1개와 no-budget 1개, 먼저 사용한 Pod 표시 |
| 첫 drain | 종료 코드, 승인·거절 메시지, 기존 Pod 삭제 여부 | 비정상 종료, 예산 회복 전 승인 1개, 나머지는 PDB 거절 |
| 소진 후 | Pending 대체 Pod, 남은 기존 Pod, PDB와 표·JSON | healthy 1, desired 1, expected 2, 예산 0, 남은 Pod no-budget |
| 회복 후 | worker2의 Ready 대체 Pod, PDB와 표·JSON | healthy 2, desired 1, expected 2, 예산 1, 남은 Pod evictable |
| 두 번째 drain | 종료 코드, eviction·성공 메시지, 최종 배치·Ready와 PDB | 종료 코드 0, 기존 Pod 모두 삭제, 대체 Pod 2개 Ready, 예산 1 |
| 비교 | 각 시점의 정확성 분류와 불일치 재현 조건 | 승인 수와 예측 수 일치 |
| 정리 | 클러스터 목록과 임시 kubeconfig 삭제 확인 | 테스트 클러스터·임시 kubeconfig 없음 |

## 정리

정상 종료뿐 아니라 중간 실패 시에도 이 실습에서 만든 클러스터와 임시 kubeconfig를 삭제합니다. 클러스터 삭제가 성공하기 전에는 kubeconfig 파일을 지우지 않습니다.

```sh
kind delete cluster --name drainsim-local --kubeconfig "$drainsimKubeconfig"
kind get clusters
```

클러스터 목록에 `drainsim-local`이 없는지 확인한 뒤 파일을 지우고, 없어졌는지 확인한 다음 변수를 해제합니다.

Bash:

```bash
rm -- "$drainsimKubeconfig"
test ! -e "$drainsimKubeconfig"
echo $?
unset drainsimKubeconfig
```

`test`의 종료 코드가 0이어야 합니다.

PowerShell:

```powershell
Remove-Item -LiteralPath $drainsimKubeconfig
Test-Path -LiteralPath $drainsimKubeconfig
Remove-Variable drainsimKubeconfig
```

`Test-Path` 결과가 `False`여야 합니다. kubeconfig 내용은 결과 기록이나 Git에 포함하지 않습니다.

## 참고

- [이슈 #38](https://github.com/drainsim-project/kube-drainsim/issues/38)
- [Kubernetes v1.34.11 PDB 컨트롤러의 updatePdbStatus](https://github.com/kubernetes/kubernetes/blob/v1.34.11/pkg/controller/disruption/disruption.go)
- [kubectl v1.34.11의 evictPods](https://github.com/kubernetes/kubernetes/blob/v1.34.11/staging/src/k8s.io/kubectl/pkg/drain/drain.go)
