# drainsim

English | [한국어](README.ko.md)

Before you drain a node, the drainsim kubectl plugin shows which Pod evictions a PodDisruptionBudget (PDB) might block. Run `kubectl drainsim <node>` to see the result and the reason for each Pod. The plugin only reads cluster data and never cordons or drains the node.

## Example output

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

| Result | Meaning |
| --- | --- |
| `evictable` | No PDB blocks the eviction in this simulation |
| `no-budget` | The budget was zero to begin with, or other Pods used it up in the simulation |
| `blocked` | The PDB allows no disruptions even when all `expectedPods` are healthy, or multiple PDBs select the Pod |
| `needs-flag` | `kubectl drain` requires the flag shown in the `REASON` column |
| `skipped` | `kubectl drain` skips this Pod |
| `undetermined` | The PDB reports an error or there is too little information to predict the outcome |

drainsim evaluates each Pod individually. If any Pod is marked `needs-flag`, `kubectl drain` stops before the first eviction.

An `evictable` result does not guarantee a successful drain or uninterrupted service. For `no-budget` and `blocked`, drainsim explains what prevents eviction. It does not predict when the budget will recover.

See [Design and scope](docs/design.md) (in Korean) for the full rules and sample JSON output.

---

## How it differs from a server dry run

`kubectl drain --dry-run=server` checks PDBs, but its default error message omits the PDB name and budget. drainsim shows both using read-only access.

| Case | `kubectl drain --dry-run=server` | `kubectl drainsim` |
| --- | --- | --- |
| The PDB starts with zero disruptions allowed | By default, kubectl waits 5 seconds after each HTTP 429 before retrying. Without `--timeout`, retries can continue indefinitely | Shows the PDB name and budget without retrying |
| Permissions beyond read access | `patch` on `nodes` unless the node is already cordoned, and `create` on `pods/eviction` to request evictions | None. See [Permissions](#permissions) |

Both comparisons use `--ignore-daemonsets --delete-emptydir-data --force=false`.

### Pods that share one PDB

Two Ready Pods on the same node share a PDB with one eviction available (`disruptionsAllowed=1`).

| Operation | Result before the budget recovers | Remaining budget |
| --- | --- | --- |
| Server dry run | Both requests succeed (HTTP 201) | 1 |
| drainsim | 1 `evictable`, 1 `no-budget`. The `REASON` column names the Pod that used the budget in the simulation | 1 |
| `kubectl drain` | 1 request succeeds (HTTP 201), 1 is denied (HTTP 429) | 0 |

A server dry run evaluates each request separately and leaves the budget unchanged. Both requests see one available disruption. During a drain, the first successful eviction uses that allowance, so the API server rejects the next request until the budget recovers.

drainsim allocates the shared budget in Pod name order. In 5 tests with isolated API servers, it correctly predicted the number of successful evictions every time. In 3 of those tests, the API server approved a different Pod first.

When the budget recovers, the drain can continue. In a v1.34.11 kind cluster with a spare node, kubectl retried one rejected eviction. The entire drain took 6.6 seconds.

---

## Installation

### Prebuilt binary

Download the archive for your platform from the [v0.1.0 release](https://github.com/drainsim-project/kube-drainsim/releases/tag/v0.1.0).

| OS | Architecture | File |
| --- | --- | --- |
| Linux | amd64, arm64 | `kubectl-drainsim_linux_<arch>.tar.gz` |
| macOS | amd64, arm64 | `kubectl-drainsim_darwin_<arch>.tar.gz` |
| Windows | amd64 | `kubectl-drainsim_windows_amd64.zip` |

**Bash (Linux or macOS)**

Run the entire block. It verifies the checksum and tests the new binary before replacing any existing installation. It updates your PATH only if the installed binary runs successfully.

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

Run this block as a single command. It uses a fresh temporary directory and stops if the download, checksum verification, or extraction fails.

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

macOS may block the first launch because the binaries lack an Apple Developer ID signature. If that happens, use `go install` below.

### go install

Building the plugin requires Go 1.27.5 or later. By default, Go 1.21 and later can download the required toolchain automatically.

```sh
go install github.com/drainsim-project/kube-drainsim/cmd/kubectl-drainsim@v0.1.0
```

Go installs the binary in `GOBIN`. If `GOBIN` is unset, it uses the `bin` directory under the path returned by `go env GOPATH`. Add the installation directory to your PATH.

### Build from source

Install Go and kubectl, then build from the repository root. See [Development environment](docs/development.md) (in Korean) for tool versions.

Bash (Linux or macOS):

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

Run `kubectl drainsim --help` to verify the installation. The PATH changes above apply only to the current shell. For future sessions, add the installation directory to your PATH permanently.

---

## Usage

```sh
kubectl drainsim worker-1
kubectl drainsim worker-1 -o json
kubectl drainsim worker-1 --kubeconfig ./kubeconfig --context my-context
kubectl drainsim worker-1 --force
kubectl drainsim --force worker-1 --delete-emptydir-data=false -o json
kubectl drainsim worker-1 --ignore-daemonsets=false
```

drainsim analyzes one node at a time. It prints a table by default. Use `-o json` for JSON output.

Pass `--kubeconfig` and `--context` after `drainsim`, before or after the node name. By default, drainsim uses the current context from the files listed in `KUBECONFIG`. If `KUBECONFIG` is unset, it reads `~/.kube/config`.

Two flags have different defaults in drainsim and `kubectl drain`. Set them to match the drain you plan to run. Flags can go before or after the node name.

| Flag | drainsim default | `kubectl drain` default |
| --- | --- | --- |
| `--force` | `false` | `false` |
| `--delete-emptydir-data` | `true` | `false` |
| `--ignore-daemonsets` | `true` | `false` |

- `--force` lets drainsim continue checking Pods that have no controller or whose DaemonSet was deleted. The remaining filters and PDB rules still apply.
- If you plan to omit `--delete-emptydir-data` from the drain, run `kubectl drainsim worker-1 --delete-emptydir-data=false`.
- If you plan to omit `--ignore-daemonsets`, run `kubectl drainsim worker-1 --ignore-daemonsets=false`. Even with `--force`, drainsim reports `needs-flag` for Pods managed by an existing DaemonSet, except those in the `Succeeded` or `Failed` phase.

drainsim writes results to standard output and exits with code 0 on success, even if a Pod is `blocked`. Configuration, API, or output errors go to standard error and cause a nonzero exit code.

---

## Permissions

drainsim uses the credentials in your kubeconfig to read the resources below. A permission or connection error stops the analysis.

| API group | Resource | Verb | Scope |
| --- | --- | --- | --- |
| core (`""`) | `nodes` | `get` | The target node, cluster-scoped |
| core (`""`) | `pods` | `list` | All namespaces |
| `apps` | `daemonsets` | `get` | Namespaces of the DaemonSets that own Pods on the node |
| `policy` | `poddisruptionbudgets` | `list` | Namespaces with Pods on the node |

### Use existing permissions

If your account already has these permissions, you can run `kubectl drainsim <node>` without creating a role or binding.

If you need additional access, ask your administrator to review your organization’s existing roles and bind one that grants the required permissions at the right scope.

### Create a ClusterRole (optional)

If no existing role fits, a cluster administrator can create one from [clusterrole.yaml](docs/examples/clusterrole.yaml). The file defines only the four read permissions above. Because Pods from any namespace can run on the target node, this example uses a ClusterRoleBinding to grant those permissions across all namespaces.

The account keeps its existing permissions. All tools that use it gain the new permissions as well. For least privilege, use a dedicated account with no other roles.

1. Check whether the role and binding names are available.

   ```sh
   kubectl get clusterroles
   kubectl get clusterrolebindings,rolebindings --all-namespaces -o wide
   ```

   Choose a different name if a ClusterRole or ClusterRoleBinding named `drainsim` already exists, or if the `ROLE` column lists `ClusterRole/drainsim`. Leave the existing role and bindings in place. Use the same unused name for the new role and binding throughout the example.

   Check both lists. If an old binding still references a deleted role, recreating that role immediately grants its permissions to the subjects of the old binding.

   Stop if either command fails.

2. Run the block for your shell. It downloads the ClusterRole into a new temporary directory and displays the file. Stop if the download fails or you see no output.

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

3. Review the role name and permissions. If you chose a new name in step 1, update `metadata.name` in the file at `$roleFile`. Run the following command in the same terminal.

   ```sh
   kubectl create -f "$roleFile"
   ```

   Avoid `kubectl apply` here. It can overwrite an existing role. If `kubectl create` returns `AlreadyExists`, go back to step 1 and choose another name.

4. Run only the command for the user, group, or ServiceAccount that needs access. Replace `alice`, `drainsim-users`, or `ops:drainsim` with the actual user, group, or `namespace:ServiceAccount`.

   User:

   ```sh
   kubectl create clusterrolebinding drainsim --clusterrole=drainsim --user=alice
   ```

   Group:

   ```sh
   kubectl create clusterrolebinding drainsim --clusterrole=drainsim --group=drainsim-users
   ```

   ServiceAccount:

   ```sh
   kubectl create clusterrolebinding drainsim --clusterrole=drainsim --serviceaccount=ops:drainsim
   ```

### Revoke access

Delete only the ClusterRoleBinding you created in this example. If you chose a different name, replace `drainsim` with that name. Ask your administrator to revoke centrally managed access and leave shared roles and bindings intact.

```sh
kubectl delete clusterrolebinding drainsim
```

Before deleting the ClusterRole itself, repeat the second command in step 1. Delete the role only if you created it and no bindings still reference it.

---

## Tested environments

drainsim follows the eviction API and `kubectl drain` behavior in Kubernetes v1.34. Official support for v1.34 ended on October 27, 2026. Results may vary outside the environments listed below.

| Environment | What we tested |
| --- | --- |
| kind v0.33.0, Kubernetes v1.34.11, kubectl v1.34.11 | [Shared budget depletion and recovery during a drain](https://github.com/drainsim-project/kube-drainsim/pull/41) (in Korean), plus retries and permissions for server dry runs |
| Isolated API servers v1.34.1, v1.35.0, v1.36.2, v1.37.0, and v1.38.0 with etcd | Evictions allowed for two Pods sharing a PDB. We set Pod and PDB status directly and ran the test once per version without controllers or a scheduler |
| kind v0.33.0, Kubernetes v1.37.0, kubectl v1.38.0 | The integration test below and the permissions required for a server dry run |

On December 31, 2026, we adapted the [shared PDB budget scenario](docs/shared-budget.md) (in Korean) for Kubernetes v1.37.0. We used kubectl v1.38.0 throughout and added two server dry runs, one before the first drain and one after the budget ran out.

| Step | Result |
| --- | --- |
| 1. Initial check (1 disruption allowed) | drainsim predicted 1 `evictable` and 1 `no-budget`. The server dry run approved both requests and left the budget at 1 |
| 2. First drain (`--timeout=30s`) | The API server approved one eviction and rejected the other because it would violate the PDB. The count matched the prediction, but a different Pod was evicted. The replacement Pod stayed Pending and the budget fell to 0. After 30 seconds, kubectl exited with code 1 |
| 3. Server dry run (`--timeout=15s`, 0 disruptions allowed) | kubectl retried every 5 seconds and exited with code 1 after 15 seconds. Its default error message omitted the PDB name. drainsim immediately showed the PDB name and `disruptionsAllowed=0, desiredHealthy=1 < expectedPods=2` |
| 4. Budget recovery and second drain | After we uncordoned the second worker, the replacement Pod became Ready and the budget returned to 1. drainsim reported `evictable` for the remaining Pod. The second drain exited with code 0 |

---

## Developer documentation

These documents are written in Korean.

- [Development environment](docs/development.md): repository setup, required tools, local checks
- [Testing guidelines](docs/testing.md): tests without a cluster, and verification of real behavior
- [Local Kubernetes verification](docs/local-cluster.md): reproducing a drain blocked by a PDB in kind
- [Shared PDB budget comparison](docs/shared-budget.md): using up and recovering a budget, compared with a real drain
- [Drain flag comparison](docs/drain-options.md): combinations of the three drain flags, compared with a real drain in kind
- [Design and scope](docs/design.md): the problem, decision rules, and output format
- [Team workflow](.github/CONTRIBUTING.md): how the team works, code review, and required checks

---

## Project status

Critical bug fixes and security updates will be considered on a best-effort basis. No new features are currently planned (maintenance mode).

- Bugs: use the [bug report form](https://github.com/drainsim-project/kube-drainsim/issues/new?template=bug_report.yml). The form is in Korean, but you can write in English.
- Security vulnerabilities: use [private vulnerability reporting](https://github.com/drainsim-project/kube-drainsim/security/advisories/new) instead of a public issue.
- We track the team’s work in [Issues](https://github.com/drainsim-project/kube-drainsim/issues). This project does not accept external contributions.

---

## License

[Apache License 2.0](LICENSE)
