# Go Toolchain & Windows Smart App Control Rules

## Context
On Windows machines with Smart App Control (SAC) in enforcement mode, unsigned executables run only when Microsoft's cloud already knows them as reputable. The official Go Windows toolchain binaries (`go.exe`, `gofmt.exe`, ...) are **not** Authenticode-signed; only the installer is. In practice:

- `go.exe` usually passes (widely seen hash), but `gofmt.exe` may be blocked: `fork/exec ...\Go\bin\gofmt.exe: An Application Control policy has blocked this file.`
- Freshly compiled binaries are blocked unpredictably: `go run` executables, `go test` binaries, and `go build` output.
- Blocks are logged in Event Viewer under `Microsoft-Windows-CodeIntegrity/Operational` (event IDs 3033 / 3077).
- SAC cannot whitelist individual apps. Turning SAC off is irreversible without reinstalling Windows, so never suggest it as the fix.

A binary signed with a local code-signing certificate (see `windows-code-signing.md` for finding or generating one) is allowed to run.

## Rules for Agents

1. **`gofmt.exe` blocked — sign the toolchain binary**:
   - The Go install lives in `Program Files`, so signing needs an **elevated** PowerShell. If the agent's shell is not elevated, give the user the commands to run instead of attempting it:
     ```powershell
     $cert = Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert | Select-Object -First 1
     Set-AuthenticodeSignature (Join-Path (go env GOROOT) "bin\gofmt.exe") -Certificate $cert
     ```
   - Repeat after every Go upgrade (the upgrade replaces the binary). Sign any other blocked tool under `$(go env GOROOT)\bin` or `$(go env GOROOT)\pkg\tool` the same way.

2. **Blocked `go test` binary — build, sign, run**:
   - Do not retry `go test` in a loop. Build the test binary, sign it, and run it directly (quote `-test.*` flags in PowerShell, or PowerShell splits them):
     ```powershell
     $cert = Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert | Select-Object -First 1
     $t = Join-Path $env:TEMP "pkg.test.exe"
     go test -c -o $t ./internal/<pkg>
     Set-AuthenticodeSignature -FilePath $t -Certificate $cert | Out-Null
     & $t '-test.v'
     Remove-Item $t
     ```

3. **Blocked `go run` — use `go build` + sign**:
   - Replace `go run ./x` with `go build -o <temp>.exe ./x`, sign the output, then execute it.

4. **Formatting without `gofmt.exe`**:
   - `go vet` does not check formatting. If `gofmt` is blocked and cannot be signed yet, format via the `go/format` package from a small throwaway program or test that runs `format.Source` over the changed files (built and signed per rule 2/3), and tell the user that `gofmt.exe` itself is still blocked.

5. **Report, don't hide**:
   - When an App Control block forces a workaround, say so in the summary (which binary was blocked and what was done), so the user can fix the root cause.
