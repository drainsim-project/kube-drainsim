# drain 옵션별 비교

`--force`, `--delete-emptydir-data`, `--ignore-daemonsets`의 조합에 따른 drainsim의 판단을 실제 `kubectl drain` 결과와 비교하는 절차입니다. PDB로 인한 차단은 [로컬 Kubernetes 검증](local-cluster.md)에서 확인합니다.

실제 drain을 실행하므로 폐기 가능한 로컬 클러스터에서만 진행합니다.

## 준비

[로컬 Kubernetes 검증](local-cluster.md)의 [준비](local-cluster.md#준비)와 [클러스터 생성](local-cluster.md#클러스터-생성)만 진행합니다. `차단 조건 준비`부터는 진행하지 않습니다. 이미 진행했다면 [정리](local-cluster.md#정리와-재실행)한 뒤 클러스터를 새로 만듭니다. 아래 명령은 전용 kubeconfig를 만든 셸에서 이어서 실행하며 Bash와 PowerShell에서 동일합니다.

대상 노드 `drainsim-local-worker`에서 다음 두 종류의 Pod를 비교합니다.

- **소유자 DaemonSet이 존재하는 Pod**: kind가 모든 노드에 배치하는 `kube-system`의 `kindnet`과 `kube-proxy` Pod를 사용합니다.
- **emptyDir을 사용하는 컨트롤러 없는 Pod**: [drain-options.yaml](examples/drain-options.yaml)이 전용 네임스페이스 `drainsim-options`에 만드는 `emptydir-demo`입니다. 이 네임스페이스에는 PDB가 없으므로 매칭되는 PDB도 없습니다.

## 초기 상태 복원

**다섯 가지 조건을 비교하기 전에 매번** 아래 명령을 실행합니다. `kubectl drain`은 옵션 때문에 중단되어도 노드를 먼저 cordon하고, drain이 성공하면 컨트롤러 없는 Pod는 다시 생성되지 않기 때문입니다.

```sh
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local uncordon drainsim-local-worker
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local apply -f docs/examples/drain-options.yaml
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local -n drainsim-options wait --for=condition=Ready pod/emptydir-demo --timeout=120s
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local -n drainsim-options get pdb
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local get pods --all-namespaces --field-selector spec.nodeName=drainsim-local-worker -o wide
```

`emptydir-demo`, `kindnet`, `kube-proxy` Pod가 모두 Ready이고 `drainsim-options`에 PDB가 없는지 확인합니다. 다른 Pod가 같은 노드에 있으면 이름을 함께 기록하고, 그 Pod의 결과와 구분합니다.

## 조건별 비교

| 조건 | `--ignore-daemonsets` | `--force` | `--delete-emptydir-data` | DaemonSet Pod | `emptydir-demo` | 실제 drain |
| --- | --- | --- | --- | --- | --- | --- |
| 1 | `true` | `false` | `false` | `skipped` | `needs-flag` (emptyDir) | 중단 |
| 2 | `true` | `true` | `false` | `skipped` | `needs-flag` (emptyDir) | 중단 |
| 3 | `true` | `false` | `true` | `skipped` | `needs-flag` (컨트롤러 없음) | 중단 |
| 4 | `true` | `true` | `true` | `skipped` | `evictable` | 성공, `emptydir-demo` 삭제 |
| 5 | `false` | `true` | `true` | `needs-flag` | `evictable` | 중단 |

조건마다 [초기 상태를 복원](#초기-상태-복원)하고 drainsim을 실제 drain보다 먼저 실행합니다. drainsim의 종료 코드는 다섯 조건에서 모두 0입니다. JSON 출력도 비교하려면 drainsim 명령에 `-o json`을 붙입니다.

조건 1:

```sh
kubectl drainsim drainsim-local-worker --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local --ignore-daemonsets=true --force=false --delete-emptydir-data=false
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local drain drainsim-local-worker --ignore-daemonsets=true --force=false --delete-emptydir-data=false --timeout=60s
```

조건 2:

```sh
kubectl drainsim drainsim-local-worker --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local --ignore-daemonsets=true --force=true --delete-emptydir-data=false
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local drain drainsim-local-worker --ignore-daemonsets=true --force=true --delete-emptydir-data=false --timeout=60s
```

조건 3:

```sh
kubectl drainsim drainsim-local-worker --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local --ignore-daemonsets=true --force=false --delete-emptydir-data=true
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local drain drainsim-local-worker --ignore-daemonsets=true --force=false --delete-emptydir-data=true --timeout=60s
```

조건 4:

```sh
kubectl drainsim drainsim-local-worker --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local --ignore-daemonsets=true --force=true --delete-emptydir-data=true
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local drain drainsim-local-worker --ignore-daemonsets=true --force=true --delete-emptydir-data=true --timeout=60s
```

조건 5:

```sh
kubectl drainsim drainsim-local-worker --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local --ignore-daemonsets=false --force=true --delete-emptydir-data=true
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local drain drainsim-local-worker --ignore-daemonsets=false --force=true --delete-emptydir-data=true --timeout=60s
```

각 drain이 끝난 직후 종료 코드를 확인하고 Pod 상태를 조회합니다. Bash에서는 `echo $?`, PowerShell에서는 `$LASTEXITCODE`를 사용합니다.

```sh
kubectl --kubeconfig "$drainsimKubeconfig" --context kind-drainsim-local get pods --all-namespaces --field-selector spec.nodeName=drainsim-local-worker -o wide
```

- **조건 1, 2, 3, 5**: 종료 코드가 0이 아니고, 오류 메시지에 필요한 옵션과 해당 Pod가 표시됩니다. 출력에 `evicting pod`로 시작하는 줄이 없고 모든 Pod가 그대로 실행 중이어야 합니다.
- **조건 4**: 종료 코드가 0이고 `emptydir-demo`가 삭제됩니다. DaemonSet Pod는 그대로 남습니다.
- **조건 5**: `emptydir-demo`는 퇴거 조건을 만족해 `evictable`이지만, DaemonSet Pod 때문에 drain 전체가 중단되므로 이 Pod의 eviction도 시작되지 않아야 합니다. `--force`는 `--ignore-daemonsets`를 대신하지 않습니다.

네 조건의 중단은 `--timeout`이 지나서 생긴 실패가 아니라 eviction 전에 kubectl의 필터가 반환한 오류입니다. timeout 메시지가 나오면 다른 원인을 먼저 확인합니다.

## 정리

중간에 실패했더라도 [정리와 재실행](local-cluster.md#정리와-재실행)에 따라 클러스터와 전용 kubeconfig를 삭제합니다. 클러스터를 삭제하면 `drainsim-options` 네임스페이스와 `emptydir-demo`도 함께 사라집니다.

## 결과 기록

조건마다 실행한 명령, drainsim의 판정과 이유, drain 종료 코드, 오류 메시지, drain 전후의 Pod 상태를 [실제 동작 비교](testing.md#실제-동작-비교)에 따라 PR 본문에 남깁니다.
