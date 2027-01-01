# drainsim

[English](README.md) | 한국어

drainsim은 노드를 drain하기 전에 PodDisruptionBudget(PDB)이 어떤 Pod의 퇴거를 막을지 예측하는 kubectl 플러그인입니다. `kubectl drainsim <node>`를 실행하면 Pod별 판정과 근거를 확인할 수 있습니다. 클러스터를 조회만 하며 노드를 cordon하거나 drain하지 않습니다.

## 출력 예시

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

| 결과 | 의미 |
| --- | --- |
| `evictable` | PDB 규칙상 퇴거할 수 있을 것으로 예측 |
| `no-budget` | 처음부터 PDB 허용량이 0이거나 다른 Pod에 예산을 먼저 배분해 남은 허용량이 없음 |
| `blocked` | 정상 Pod 수가 `expectedPods`에 도달해도 허용량이 0이거나 여러 PDB가 같은 Pod를 선택함 |
| `needs-flag` | `kubectl drain`을 실행할 때 `REASON` 열에 표시된 옵션이 필요함 |
| `skipped` | `kubectl drain`의 퇴거 대상에서 제외됨 |
| `undetermined` | PDB에 오류가 있거나 판단에 필요한 정보가 부족함 |

drainsim은 Pod별로 결과를 표시합니다. `needs-flag`가 하나라도 있으면 `kubectl drain`은 첫 Pod를 퇴거하기 전에 중단됩니다.

`evictable`이어도 drain 전체의 성공이나 서비스 가용성을 보장할 수는 없습니다. `no-budget`과 `blocked`는 현재 퇴거가 어려운 이유를 보여 줍니다. 예산 회복 시점은 예측하지 않습니다.

자세한 판정 기준과 JSON 출력 예시는 [설계와 범위](docs/design.md)를 참고하세요.

---

## 서버 dry-run과의 차이

`kubectl drain --dry-run=server`도 PDB를 확인하지만 기본 오류 메시지에는 PDB 이름과 허용량이 나오지 않습니다. drainsim은 조회 권한만으로 두 정보를 모두 보여 줍니다.

| 조건 | `kubectl drain --dry-run=server` | `kubectl drainsim` |
| --- | --- | --- |
| PDB의 `disruptionsAllowed`가 0이라 Ready 상태인 Pod의 퇴거가 거절될 때 | 기본 설정에서는 HTTP 429를 받으면 5초 후 재시도. `--timeout`을 지정하지 않으면 재시도가 끝나지 않을 수 있음 | 재시도 없이 PDB 이름과 허용량 표시 |
| 조회 외에 필요한 권한 | 아직 cordon하지 않은 노드에는 `nodes`의 `patch`, 퇴거 요청에는 `pods/eviction`의 `create` | 없음. [조회 권한](#조회-권한)만 필요 |

두 비교 모두 `--ignore-daemonsets --delete-emptydir-data --force=false`를 사용했습니다.

### PDB 하나를 공유하는 Pod

같은 노드에 있는 Ready 상태의 Pod 2개가 PDB 하나를 공유합니다. 현재 이 PDB가 허용하는 퇴거는 1건입니다(`disruptionsAllowed=1`).

| 비교 대상 | 예산 회복 전 결과 | 남은 허용량 |
| --- | --- | --- |
| 서버 dry-run | 2건 모두 승인(HTTP 201) | 1 |
| drainsim | `evictable` 1개, `no-budget` 1개. `REASON` 열에 예산을 먼저 사용한 Pod 이름 표시 | 1 |
| 실제 `kubectl drain` | 1건 승인(HTTP 201), 1건 거절(HTTP 429) | 0 |

서버 dry-run은 각 요청을 따로 평가하고 예산 차감 내역을 저장하지 않습니다. 두 요청 모두 허용량이 1인 상태에서 승인되는 이유입니다. 실제 drain에서는 첫 퇴거가 예산을 소진하므로 허용량이 회복될 때까지 다음 요청이 거절됩니다.

drainsim은 Pod 이름순으로 예산을 배분합니다. 격리된 API 서버에서 5회 실험한 결과, 승인 건수는 매번 예측과 일치했습니다. 다만 그중 3회는 API 서버가 다른 Pod의 퇴거를 먼저 승인했습니다.

예산이 회복되면 drain을 계속할 수 있습니다. 여유 노드가 있던 v1.34.11 kind 클러스터에서는 kubectl이 거절된 퇴거 요청을 다시 보냈고, 전체 drain에 6.6초가 걸렸습니다.

---

## 설치

### 실행 파일

[v0.1.0 릴리스](https://github.com/drainsim-project/kube-drainsim/releases/tag/v0.1.0)에서 플랫폼에 맞는 압축 파일을 내려받습니다.

| 운영체제 | 아키텍처 | 파일 |
| --- | --- | --- |
| Linux | amd64, arm64 | `kubectl-drainsim_linux_<arch>.tar.gz` |
| macOS | amd64, arm64 | `kubectl-drainsim_darwin_<arch>.tar.gz` |
| Windows | amd64 | `kubectl-drainsim_windows_amd64.zip` |

**Bash (Linux 또는 macOS)**

아래 명령을 한 번에 실행합니다. 기존 파일을 교체하기 전에 체크섬을 검증하고 새 실행 파일이 동작하는지 확인합니다. 설치한 파일이 정상적으로 실행되면 설치 경로를 PATH에 추가합니다.

```bash
bash <<'BASH' && export PATH="$HOME/.local/bin:$PATH"
set -euo pipefail
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
cd "$work"

os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m | sed -e 's/x86_64/amd64/' -e 's/aarch64/arm64/')
file="kubectl-drainsim_${os}_${arch}.tar.gz"
url="https://github.com/drainsim-project/kube-drainsim/releases/download/v0.1.0"
curl -fLO "$url/$file"
curl -fLO "$url/checksums.txt"

awk -v file="$file" '
  NF == 2 && ($2 == file || $2 == "*" file) { print $1 "  " file; count++ }
  END { if (count != 1) exit 1 }
' checksums.txt > checksum || { echo "Expected one checksum for $file" >&2; exit 1; }
if [[ "$os" == darwin ]]; then
  shasum -a 256 -c checksum
else
  sha256sum -c checksum
fi

tar -xzf "$file" kubectl-drainsim
./kubectl-drainsim --help >/dev/null
mkdir -p "$HOME/.local/bin"
mv kubectl-drainsim "$HOME/.local/bin/"
"$HOME/.local/bin/kubectl-drainsim" --help
BASH
```

**PowerShell (Windows)**

아래 코드를 한 번에 실행합니다. 매번 새 임시 폴더를 사용하며, 다운로드나 체크섬 검증, 압축 해제에 실패하면 설치를 중단합니다.

```powershell
& {
    $ErrorActionPreference = 'Stop'
    $work = Join-Path ([IO.Path]::GetTempPath()) ([IO.Path]::GetRandomFileName())
    New-Item -ItemType Directory -Path $work | Out-Null

    $url = "https://github.com/drainsim-project/kube-drainsim/releases/download/v0.1.0"
    $file = "kubectl-drainsim_windows_amd64.zip"
    $archive = Join-Path $work $file
    $checksums = Join-Path $work "checksums.txt"
    Invoke-WebRequest -UseBasicParsing "$url/$file" -OutFile $archive
    Invoke-WebRequest -UseBasicParsing "$url/checksums.txt" -OutFile $checksums

    $pattern = '^[0-9a-f]{64}\s+\*?' + [regex]::Escape($file) + '$'
    $entries = @(Get-Content -LiteralPath $checksums | Where-Object { $_ -match $pattern })
    if ($entries.Count -ne 1) { throw "Expected one checksum for $file" }
    if ((Get-FileHash -LiteralPath $archive -Algorithm SHA256).Hash -ne $entries[0].Substring(0, 64)) {
        throw "Checksum mismatch for $file"
    }

    $out = Join-Path $work "extracted"
    Expand-Archive -LiteralPath $archive -DestinationPath $out
    $exe = Join-Path $out "kubectl-drainsim.exe"
    if (-not (Test-Path -LiteralPath $exe -PathType Leaf)) { throw "Missing kubectl-drainsim.exe" }

    $drainsimBin = Join-Path $env:LOCALAPPDATA "drainsim\bin"
    New-Item -ItemType Directory -Path $drainsimBin -Force | Out-Null
    Copy-Item -LiteralPath $exe -Destination $drainsimBin -Force
    $env:PATH = "$drainsimBin;$env:PATH"
}
```

macOS용 실행 파일에는 Apple Developer ID 서명이 없어 첫 실행이 차단될 수 있습니다. 이 경우 아래 `go install` 명령으로 설치하세요.

### go install

빌드에는 Go 1.27.5 이상이 필요합니다. 기본 설정을 사용하는 Go 1.21 이상에서는 필요한 버전을 자동으로 내려받습니다.

```sh
go install github.com/drainsim-project/kube-drainsim/cmd/kubectl-drainsim@v0.1.0
```

`GOBIN`을 설정했다면 해당 디렉터리를 PATH에 추가합니다. 설정하지 않았다면 `go env GOPATH`가 출력하는 첫 번째 경로 아래의 `bin` 디렉터리를 추가합니다.

### 소스 빌드

Go와 kubectl을 준비한 뒤 저장소 루트에서 빌드합니다. 필요한 도구와 버전은 [개발 환경](docs/development.md)을 참고하세요.

Bash (Linux 또는 macOS):

```bash
mkdir -p "$HOME/.local/bin"
go build -o "$HOME/.local/bin/kubectl-drainsim" ./cmd/kubectl-drainsim
export PATH="$HOME/.local/bin:$PATH"
```

PowerShell (Windows):

```powershell
$drainsimBin = Join-Path $env:LOCALAPPDATA "drainsim\bin"
New-Item -ItemType Directory -Path $drainsimBin -Force | Out-Null
go build -o (Join-Path $drainsimBin "kubectl-drainsim.exe") ./cmd/kubectl-drainsim
$env:PATH = "$drainsimBin;$env:PATH"
```

설치 후 `kubectl drainsim --help`로 실행을 확인합니다. 위 명령으로 변경한 PATH는 현재 터미널에만 적용됩니다. 새 터미널에서도 사용하려면 설치 디렉터리를 PATH에 영구 등록하세요.

---

## 사용법

```sh
kubectl drainsim worker-1
kubectl drainsim worker-1 -o json
kubectl drainsim worker-1 --kubeconfig ./kubeconfig --context my-context
kubectl drainsim worker-1 --force
kubectl drainsim --force worker-1 --delete-emptydir-data=false -o json
kubectl drainsim worker-1 --ignore-daemonsets=false
```

한 번에 노드 하나를 분석합니다. 기본 출력은 표입니다. JSON으로 보려면 `-o json`을 붙입니다.

`--kubeconfig`와 `--context`는 `drainsim` 뒤에 지정합니다. 노드 이름 앞뒤 어느 쪽에 써도 됩니다. 생략하면 `KUBECONFIG`에 지정된 설정의 현재 컨텍스트를 사용합니다. `KUBECONFIG`가 없으면 `~/.kube/config`를 읽습니다.

아래 옵션 중 두 가지는 `kubectl drain`과 기본값이 다릅니다. 실제 drain에 사용할 조건에 맞춰 노드 이름 앞이나 뒤에 옵션을 지정합니다.

| 옵션 | drainsim 기본값 | `kubectl drain` 기본값 |
| --- | --- | --- |
| `--force` | `false` | `false` |
| `--delete-emptydir-data` | `true` | `false` |
| `--ignore-daemonsets` | `true` | `false` |

- `--force`를 켜면 컨트롤러가 없거나 소유자 DaemonSet이 삭제된 Pod에도 나머지 필터와 PDB 규칙을 적용합니다.
- 실제 drain에서 `--delete-emptydir-data`를 생략한다면 `kubectl drainsim worker-1 --delete-emptydir-data=false`로 분석합니다.
- `--ignore-daemonsets`를 생략한다면 `kubectl drainsim worker-1 --ignore-daemonsets=false`로 분석합니다. 이때 소유자 DaemonSet이 있는 Pod는 `--force`를 켜도 `needs-flag`로 표시됩니다. `Succeeded` 또는 `Failed` 상태의 Pod는 이 검사에서 제외됩니다.

drainsim은 분석 결과를 표준 출력에 씁니다. `blocked`인 Pod가 있어도 분석과 출력을 마치면 종료 코드는 0입니다. 설정, 조회 또는 출력 중 오류가 발생하면 표준 오류에 원인을 쓰고 0이 아닌 코드로 종료합니다.

---

## 조회 권한

drainsim은 kubeconfig에 지정된 계정으로 아래 리소스를 조회합니다. 권한이 부족하거나 통신 오류가 발생하면 분석을 중단합니다.

| API 그룹 | 리소스 | 동작 | 범위 |
| --- | --- | --- | --- |
| 코어 (`""`) | `nodes` | `get` | 대상 노드, 클러스터 범위 |
| 코어 (`""`) | `pods` | `list` | 모든 네임스페이스 |
| `apps` | `daemonsets` | `get` | 대상 노드의 Pod를 관리하는 DaemonSet이 있는 네임스페이스 |
| `policy` | `poddisruptionbudgets` | `list` | 대상 노드의 Pod가 속한 네임스페이스 |

### 기존 권한 사용

계정에 위 권한이 있다면 역할이나 바인딩을 새로 만들 필요 없이 `kubectl drainsim <node>`를 실행하면 됩니다.

권한이 부족하다면 관리자에게 요청하세요. 관리자는 조직에서 쓰는 기존 역할 중 권한과 적용 범위가 맞는 역할을 계정에 연결할 수 있습니다.

### 새 ClusterRole 구성 (선택 사항)

적합한 역할이 없을 때는 클러스터 관리자가 [clusterrole.yaml](docs/examples/clusterrole.yaml)로 새 역할을 만들 수 있습니다. 이 파일에는 위 네 가지 조회 권한만 정의돼 있습니다. 대상 노드에 여러 네임스페이스의 Pod가 함께 배치될 수 있어 이 예제에서는 ClusterRoleBinding으로 모든 네임스페이스에 조회 권한을 부여합니다.

같은 계정으로 실행하는 다른 도구에도 이 권한이 적용됩니다. 기존 권한도 유지되므로 위 네 가지 조회 권한만 부여하려면 다른 역할이 없는 전용 계정을 사용합니다.

1. 역할과 바인딩에 쓸 이름이 이미 사용 중인지 확인합니다.

   ```sh
   kubectl get clusterroles
   kubectl get clusterrolebindings,rolebindings --all-namespaces -o wide
   ```

   이름이 `drainsim`인 ClusterRole이나 ClusterRoleBinding이 있거나 `ROLE` 열에 `ClusterRole/drainsim`이 보이면 기존 역할과 바인딩은 그대로 둡니다. 두 목록에 없는 새 이름을 골라 이후 명령에서 역할과 바인딩에 같은 이름을 사용합니다.

   역할이 삭제된 뒤에도 바인딩은 남아 있을 수 있습니다. 같은 이름으로 역할을 다시 만들면 기존 바인딩에 연결된 계정에 즉시 권한이 부여되므로 두 목록을 모두 확인합니다.

   두 명령 중 하나라도 실패하면 다음 단계로 넘어가지 않습니다.

2. 사용 중인 셸에 맞는 코드 블록 하나를 실행합니다. 새 임시 폴더에 ClusterRole 파일을 내려받아 내용을 표시합니다. 오류가 나거나 내용이 보이지 않으면 중단합니다.

   Bash

   ```bash
   roleFile=''
   roleDir=$(mktemp -d) &&
     curl -fsSL https://raw.githubusercontent.com/drainsim-project/kube-drainsim/v0.1.0/docs/examples/clusterrole.yaml -o "$roleDir/clusterrole.yaml" &&
     cat "$roleDir/clusterrole.yaml" &&
     roleFile="$roleDir/clusterrole.yaml"
   ```

   PowerShell

   ```powershell
   $roleFile = $null
   $roleFile = & {
       $ErrorActionPreference = 'Stop'
       $dir = Join-Path ([IO.Path]::GetTempPath()) ([IO.Path]::GetRandomFileName())
       New-Item -ItemType Directory -Path $dir | Out-Null
       $yaml = Join-Path $dir "clusterrole.yaml"
       $url = "https://raw.githubusercontent.com/drainsim-project/kube-drainsim/v0.1.0/docs/examples/clusterrole.yaml"
       Invoke-WebRequest -UseBasicParsing $url -OutFile $yaml
       Get-Content -LiteralPath $yaml | Out-Host
       $yaml
   }
   ```

3. 역할 이름과 권한을 확인합니다. 1단계에서 새 이름을 골랐다면 `$roleFile`이 가리키는 파일의 `metadata.name`을 수정합니다. 같은 터미널에서 다음 명령으로 역할을 만듭니다.

   ```sh
   kubectl create -f "$roleFile"
   ```

   `kubectl apply`는 기존 역할을 덮어쓸 수 있으므로 사용하지 않습니다. `kubectl create`에서 `AlreadyExists` 오류가 나면 1단계로 돌아가 다른 이름을 고릅니다.

4. 아래 세 명령 중 권한을 부여할 대상에 맞는 명령 하나만 실행합니다. `alice`, `drainsim-users`, `ops:drainsim`은 각각 실제 사용자, 그룹, `네임스페이스:ServiceAccount`로 바꿉니다.

   사용자:

   ```sh
   kubectl create clusterrolebinding drainsim --clusterrole=drainsim --user=alice
   ```

   그룹:

   ```sh
   kubectl create clusterrolebinding drainsim --clusterrole=drainsim --group=drainsim-users
   ```

   ServiceAccount:

   ```sh
   kubectl create clusterrolebinding drainsim --clusterrole=drainsim --serviceaccount=ops:drainsim
   ```

### 권한 회수

아래 명령으로 이 예제에서 직접 만든 ClusterRoleBinding만 삭제합니다. 다른 이름을 사용했다면 `drainsim`을 해당 이름으로 바꿉니다. 조직에서 관리하는 역할과 바인딩은 그대로 두고 관리자에게 권한 회수를 요청하세요.

```sh
kubectl delete clusterrolebinding drainsim
```

직접 만든 ClusterRole도 삭제하려면 1단계의 두 번째 명령을 다시 실행합니다. 이 역할을 참조하는 바인딩이 없을 때만 삭제합니다.

---

## 검증 범위

drainsim은 Kubernetes v1.34의 퇴거 API와 `kubectl drain` 동작을 기준으로 판정합니다. v1.34의 공식 지원은 2026년 10월 27일에 종료됐습니다. 아래 환경과 다른 조건에서는 결과가 달라질 수 있습니다.

| 환경 | 검증 항목 |
| --- | --- |
| kind v0.33.0, Kubernetes v1.34.11, kubectl v1.34.11 | [실제 drain 중 공유 예산 소진과 회복](https://github.com/drainsim-project/kube-drainsim/pull/41), 서버 dry-run의 재시도와 필요 권한 |
| 격리된 API 서버 v1.34.1, v1.35.0, v1.36.2, v1.37.0, v1.38.0과 etcd | PDB를 공유하는 Pod 2개의 퇴거 승인 건수. 컨트롤러와 스케줄러 없이 Pod와 PDB 상태를 직접 설정해 버전별로 한 번씩 검증 |
| kind v0.33.0, Kubernetes v1.37.0, kubectl v1.38.0 | 아래 통합 테스트와 서버 dry-run에 필요한 권한 |

2026년 12월 31일, Kubernetes v1.37.0에서 [공유 PDB 예산 비교](docs/shared-budget.md) 시나리오를 검증했습니다. 모든 단계에서 kubectl v1.38.0을 사용했습니다. 첫 drain 직전과 예산이 소진된 뒤에 서버 dry-run을 한 번씩 추가했습니다.

| 단계 | 결과 |
| --- | --- |
| 1. 최초 분석(허용량 1) | drainsim은 `evictable` 1개와 `no-budget` 1개로 예측했습니다. 서버 dry-run은 두 요청을 모두 승인했고 허용량은 1로 유지됐습니다. |
| 2. 첫 번째 drain(`--timeout=30s`) | 1건은 승인되고 1건은 PDB 위반으로 거절됐습니다. 승인 건수는 예측과 같았지만 퇴거된 Pod는 달랐습니다. 대체 Pod는 Pending 상태로 남았고 허용량은 0이 됐습니다. kubectl은 30초 후 코드 1로 종료했습니다. |
| 3. 서버 dry-run(`--timeout=15s`, 허용량 0) | kubectl은 5초마다 재시도하다 15초 후 코드 1로 종료했습니다. 기본 오류 메시지에는 PDB 이름이 없었습니다. drainsim은 같은 상태에서 PDB 이름과 `disruptionsAllowed=0, desiredHealthy=1 < expectedPods=2`를 바로 표시했습니다. |
| 4. 예산 회복과 두 번째 drain | 두 번째 worker의 cordon을 해제하자 대체 Pod가 Ready 상태가 되고 허용량이 1로 회복됐습니다. drainsim은 남은 Pod를 `evictable`로 판정했고 두 번째 drain은 코드 0으로 종료했습니다. |

---

## 개발 문서

- [개발 환경](docs/development.md): 저장소 준비, 필요한 도구, 로컬 검사
- [테스트 기준](docs/testing.md): 클러스터 없는 테스트와 실제 동작 검증의 구분
- [로컬 Kubernetes 검증](docs/local-cluster.md): kind에서 PDB 차단 사례 재현
- [공유 PDB 예산 비교](docs/shared-budget.md): 예산 소진과 회복을 실제 drain과 비교
- [drain 옵션별 비교](docs/drain-options.md): kind에서 세 가지 drain 옵션의 조합을 실제 drain과 비교
- [설계와 범위](docs/design.md): 해결할 문제, 판단 규칙, 결과 형식
- [협업 안내](.github/CONTRIBUTING.md): 팀의 작업 절차, 코드 리뷰, 필수 검사 기준

---

## 프로젝트 상태

중대한 버그 수정과 보안 업데이트는 가능한 범위에서 검토합니다. 현재 신규 기능 개발 계획은 없습니다(제한적 유지보수).

- 버그: [버그 제보 양식](https://github.com/drainsim-project/kube-drainsim/issues/new?template=bug_report.yml)으로 알려 주세요.
- 보안 취약점: 공개 이슈 대신 [비공개 취약점 신고](https://github.com/drainsim-project/kube-drainsim/security/advisories/new)로 알려 주세요.
- 이 프로젝트는 외부 기여를 받지 않습니다. 팀의 작업은 [Issues](https://github.com/drainsim-project/kube-drainsim/issues)에서 관리합니다.

---

## 라이선스

[Apache License 2.0](LICENSE)
