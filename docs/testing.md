# 테스트 기준

변경을 검증할 때 어떤 테스트를 고르고 무엇을 확인하는지 설명합니다. 결과는 [설계 문서의 정확성 기준](design.md#정확성-기준)으로 판단합니다.

## 테스트의 구분

| 종류 | 확인하는 내용 | 실제 클러스터 |
| --- | --- | --- |
| 분석 단위 테스트 | 주어진 Pod와 PDB 상태의 매칭, 판단 근거, `undetermined` 처리 | 필요 없음 |
| 출력 테스트 | 터미널과 JSON 출력, 오류 처리 | 필요 없음 |
| CLI 연결 테스트 | 인자 처리, 조회와 분석 및 출력 연결, 오류 반환 | 필요 없음 |
| 조회 코드 테스트 | API 요청과 응답 처리, 주입한 오류에 대한 동작 | fake client로 일부 확인 |
| 실제 동작 비교 | PDB, eviction, drain의 실제 결과와 분석의 일치 | 필요 |

일반 `go test`는 실제 클러스터에 접속하지 않아야 합니다. 클러스터가 필요한 통합 테스트는 그 테스트를 추가하는 PR에서 실행 방법과 함께 분리합니다.

실제 API 서버의 처리, PDB 상태 갱신, eviction과 재배치 동작에 영향을 주는 변경은 kind에서 확인합니다. 로컬 검사 명령과 옵션은 [개발 환경](development.md#로컬-검사)에 있습니다.

## 예시 데이터와 fake client

`go test ./internal/analyze`는 PDB 상태의 세대 갱신 지연, 음수 예산,
`disruptedPods` 2,000개와 2,001개의 경계, `DisruptionAllowed`의 `SyncFailed`를 검증합니다.
예산이 양수인 상태에서 기대 Pod 수가 0 이하이거나 예산이 정상 Pod 수에서 최소 유지 수를 뺀 값보다 크면
`undetermined`로 분류하는지 확인합니다. eviction 직후 예산 선차감과 롤링 업데이트 중
기대 복제본 수를 초과한 정상 Pod는 허용합니다. 이때 예산이 1이면 Ready Pod 두 개 중 하나만 예산을 씁니다.

공유 예산 테스트는 기존 기록이 1,999개와 2,000개일 때 신규 Pod 두 개를 순서대로 처리합니다.
기록이 2,001개가 되면 다음 요청부터 예산 소진보다 한도 초과를 우선하는지 확인합니다.
기존 이름을 갱신하면 예산만 차감하고, PDB 검사 생략이나 Ready 정책 예외는 기록도 늘리지 않습니다.

예산 판단은 원래 `disruptionsAllowed`가 0이면 `desiredHealthy`와 `expectedPods`를 비교해
`blocked`와 `no-budget`을 구분하고, 양수이면 같은 PDB를 공유하는 Pod가 남은 예산을 나눠 쓰며
다 쓴 뒤의 Pod는 `no-budget`으로 분류하는지 검증합니다. PDB는 네임스페이스와 이름으로 구분합니다.
연결 테스트는 Ready 정책 예외가 상태 검사보다 우선하고, 앞선 검사에서 결과가 정해진 Pod는
예산을 쓰지 않는지 확인합니다. 예산은 Pod의 네임스페이스와 이름순으로 배분하되 결과는 입력 순서를
유지하며, 같은 Snapshot을 다시 분석해도 결과가 같고 입력이 바뀌지 않는지도 확인합니다.
이 테스트는 메모리 내 입력을 사용하며 실제 PDB 컨트롤러 갱신이나 eviction 동작을 검증하지 않습니다.

emptyDir 필터 단위 테스트는 `spec.volumes`의 선언 순서와 마운트 여부에 관계없이
Memory 방식까지 감지하는지 확인합니다. 볼륨이 없거나 ConfigMap, Secret, PVC, hostPath만
있으면 다음 검사로 넘깁니다. emptyDir이 있는 Running 또는 Pending 상태의 Pod는
`DeleteEmptyDirData`가 false일 때만 `needs-flag`로 판정합니다. Succeeded 또는 Failed
상태의 Pod는 옵션과 관계없이 다음 검사로 넘깁니다.

drain 필터는 kubectl v1.34.11을 기준으로 공통 도우미가 만든 Pod를 사용해 검증합니다.
`filterDaemonSet`과 `filterUnreplicated`의 테이블 테스트는 `IgnoreDaemonSets`를 켠 상태에서
`Force`가 false이면 컨트롤러가 없거나 소유자 DaemonSet이 삭제된 Pod가 기존 이유로
`needs-flag`가 되고, true이면 빈 판정과 `done=false`를 반환하여 다음 검사로 넘어가는지 확인합니다.
Controller 표시 없는 소유자 참조, DaemonSet의 namespace와 이름 및 API 그룹,
Succeeded와 Failed 상태도 확인합니다. 삭제된 DaemonSet과 mirror 조건이 겹쳐도
`Force`로 DaemonSet 검사를 통과한 결과를 `evictable`로 확정하지 않는지 검증합니다.

`IgnoreDaemonSets`와 `Force`의 네 가지 조합은 별도의 테이블 테스트로 확인합니다.
소유자 DaemonSet이 존재하는 Running 또는 Pending 상태의 Pod는 `Force`와 관계없이
`IgnoreDaemonSets`가 true이면 `skipped`, false이면 `needs-flag`입니다. 소유자 DaemonSet이
삭제되었거나 namespace 또는 이름이 다른 DaemonSet만 있으면 `IgnoreDaemonSets`와 관계없이
`Force`에 따라 판정합니다. Succeeded 또는 Failed 상태의 DaemonSet Pod와 DaemonSet이
관리하지 않는 Pod는 모든 조합에서 다음 검사로 넘깁니다.

`filterPod` 테스트는 DaemonSet, mirror Pod, emptyDir, 컨트롤러 유무 순서로 검사하는지
확인합니다. 소유자 DaemonSet이 삭제된 mirror Pod는 `Force`가 true여도 `skipped`이며,
`Force`와 `DeleteEmptyDirData`가 모두 false이면 컨트롤러가 없고 emptyDir을 사용하는 Pod는
emptyDir 때문에 `needs-flag`가 됩니다.
`IgnoreDaemonSets`가 false이면 소유자 DaemonSet이 존재하는 Pod는 mirror 조건이나 emptyDir이 겹쳐도
DaemonSet 때문에 `needs-flag`가 됩니다.
`Analyze` 테스트는 같은 PDB를 공유하는 Ready Pod 중 `Force`로 필터를 통과한 Pod가
예산 배분에 포함되고, emptyDir 검사에서 `needs-flag`가 된 Pod와 DaemonSet 검사에서 `skipped`나
`needs-flag`가 된 Pod는 예산을 쓰지 않는지 확인합니다.

`internal/collect.Pods`는 대상 노드의 Pod 전체와 종료되지 않은 Pod의 소유자 DaemonSet을
조회해 `analyze.Snapshot`을 반환합니다. PDB 조회는 포함하지 않으므로 PDB 분석 전에
별도로 채워야 합니다. DaemonSet이 NotFound여도 Pod는 유지하며, 다른 조회 오류는
부분 Snapshot을 사용하지 않도록 호출자에게 반환합니다.

`go test ./internal/collect`는 fake client에 기록된 전체 네임스페이스 Pod 조회 요청과
`spec.nodeName` 조건, 소유자 조회 대상과 중복 제거, NotFound 및 조회 오류 처리를 검증합니다.
DaemonSet 조회 오류 메시지에서 이름의 제어 문자가 이스케이프되는지도 확인합니다.
실제 API 서버의 필터링이나 drain 동작을 검증하는 테스트는 아닙니다.

`internal/collect.PDBs`는 대상 Pod가 속한 네임스페이스별로 PDB를 한 번씩 조회합니다.
fake client 테스트로 조회 범위와 중복 제거, 빈 Pod 목록의 조회 생략, 빈 네임스페이스 거부,
PDB 필드 보존과 조회 실패 시 부분 결과를 반환하지 않는지 확인합니다.
PDB가 없는 경우는 빈 결과로 성공하며, 실제 API 서버의 권한 검사는 검증하지 않습니다.

- 예시 데이터는 해당 테스트 패키지의 `testdata/`에 둡니다. 판단에 쓰는 필드와 상태만 넣고, 어떤 상황인지 테스트 이름이나 주석으로 밝힙니다.
- PDB 상태(`disruptionsAllowed`, `currentHealthy` 등)를 직접 적었다면 그 값은 컨트롤러가 계산한 결과가 아니라 테스트의 전제입니다.
- `client-go`의 fake client는 API 서버의 기본값 적용, 검증, 컨트롤러 동작을 흉내 내지 않습니다. fake client로는 요청과 응답 처리, 오류 전달 및 메모리 내 분석 연결을 확인하고, 실제 PDB와 drain 동작은 kind에서 확인합니다.

## CLI와 출력

```sh
go test ./cmd/kubectl-drainsim ./internal/output
```

CLI 연결 테스트는 Kubernetes fake client와 출력 버퍼를 주입해 `run`의 반환값과 요청을 확인합니다. 기본 표와 JSON에 실제 분석 결과가 담기는지, `--kubeconfig`와 `--context`가 전달되는지, 조회에는 `get`과 `list`만 사용하는지 검증합니다. 잘못된 인자나 출력 형식 및 도움말 요청은 클라이언트를 만들지 않는지 확인합니다. Node NotFound와 PDB 조회 거절 시 결과를 출력하지 않고 오류를 반환하며, 존재하는 빈 노드는 `pods: []`로 성공하는지도 확인합니다.

drain 옵션을 생략한 경우와 `--force=false --ignore-daemonsets=true --delete-emptydir-data=true`를 명시한 경우의 결과를 비교합니다. 소유자가 있는 DaemonSet Pod와 emptyDir을 쓰는 컨트롤러 없는 Pod를 한 노드에 두고, 세 옵션을 노드 이름 앞뒤에 조합해도 표와 JSON에 같은 판정과 이유가 표시되는지, 잘못된 bool 값을 입력하면 클라이언트를 만들기 전에 오류를 반환하는지 확인합니다.

오류 메시지 테스트는 표준 오류에 쓸 메시지의 제어 문자가 이스케이프되는지 확인합니다. Kubernetes API 오류에서는 줄바꿈과 탭도 바꾸고, 로그인 플러그인의 설치 안내처럼 여러 줄로 된 다른 오류에서는 줄바꿈과 탭을 유지해야 합니다.

출력 테스트는 표의 머리글과 입력 순서, JSON의 필드와 Pod 순서 및 빈 Pod와 PDB 배열을 확인합니다. 판단 이유에 줄바꿈이나 탭 같은 제어 문자가 있어도 표에는 `\n`, `\t`처럼 표시되어 Pod 하나가 한 행에 유지되는지, JSON에는 원래 문자열이 보존되는지 확인합니다. 출력 대상의 쓰기 오류를 반환하는지도 검증합니다. JSON은 역직렬화한 값뿐 아니라 원문 출력에도 `>=`와 `<` 비교 연산자가 그대로 표시되는지 확인합니다.

ClusterRole 테스트는 drainsim을 실행해 fake client에 기록된 요청과 [예제](examples/clusterrole.yaml)의 권한을 API 그룹, 리소스, 동작의 조합으로 비교합니다. 빠진 권한과 남는 권한 모두 실패로 처리하며, DaemonSet 조회가 빠지지 않도록 DaemonSet이 소유한 Pod를 테스트 데이터에 포함합니다. README의 조회 권한 표는 비교하지 않으므로 조회 요청을 바꾸면 예제와 표를 함께 수정합니다.

이 테스트는 실제 kubeconfig 인증이나 API 서버의 권한 검사, kubectl의 플러그인 탐색 또는 프로세스 종료 코드를 검증하지 않습니다. 실제 클러스터에서의 조회와 분석 및 drain 결과 비교는 아래 kind 절차로 확인합니다.

## 실제 동작 비교

[로컬 Kubernetes 검증](local-cluster.md)의 kind 환경에서 다음 순서로 확인합니다.

1. 분석 시점의 Pod 배치와 Ready 상태, PDB 상태를 확인합니다.
2. drain 전에 drainsim의 분석 결과와 근거를 기록합니다.
3. 실제 drain을 실행하고 종료 코드, eviction 거절 메시지, Pod 상태를 확인합니다.
4. drain 성공과 대체 Pod의 Ready는 따로 확인합니다. 실제 요청을 처리하는 워크로드를 검증할 때는 서비스 가용성도 별도로 확인합니다. 기본 `pause` 예제는 요청을 처리하지 않으므로 서비스 가용성 검사에서 제외합니다.
5. 예상과 실제의 차이를 정확성 기준의 분류로 기록합니다.

`--force`, `--delete-emptydir-data`, `--ignore-daemonsets`에 따른 판단은 [drain 옵션별 비교](drain-options.md)의 다섯 가지 조건으로 확인합니다.

사용한 도구 버전과 manifest, 분석 결과, 실제 결과와 로그를 PR 본문의 검증 항목([PR 템플릿](../.github/PULL_REQUEST_TEMPLATE.md))에 남깁니다.

## 참고

- [client-go fake client](https://pkg.go.dev/k8s.io/client-go/testing)
- [kubectl drain](https://kubernetes.io/docs/reference/kubectl/generated/kubectl_drain/)
