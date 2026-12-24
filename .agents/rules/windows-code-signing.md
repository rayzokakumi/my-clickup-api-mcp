# Windows Code Signing & Application Control Rules

## Context
On Windows 11 systems with Application Control (WDAC) or Smart App Control (SAC) enabled, locally compiled native binaries (Go, Rust, C/C++, etc.) are blocked by default (`An Application Control policy has blocked this file`) because newly compiled executables have an unknown hash and lack a trusted digital signature.

## Rules for Agents

1. **Automatic Code Signing on Local Builds**:
   - Whenever building or installing a local executable on Windows that may be executed directly by the user or an MCP host, ensure the binary is signed with Authenticode.
   - Do NOT hardcode personal names, specific usernames, or machine paths in signing scripts or certificate subjects.

2. **Self-Contained & Machine-Agnostic Signing Pattern**:
   - Prefer searching for an existing Code Signing certificate first:
     ```powershell
     $cert = Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert 2>$null | Select-Object -First 1
     ```
   - If no Code Signing certificate exists on the machine, auto-generate a generic local development certificate and add it to `Cert:\CurrentUser\TrustedPublisher`:
     ```powershell
     $cert = New-SelfSignedCertificate -Type CodeSigningCert -Subject "CN=Local Development Code Signing" -CertStoreLocation "Cert:\CurrentUser\My"
     $store = Get-Item Cert:\CurrentUser\TrustedPublisher
     $store.Open([System.Security.Cryptography.X509Certificates.OpenFlags]::ReadWrite)
     $store.Add($cert)
     $store.Close()
     ```
   - Sign the target binary:
     ```powershell
     Set-AuthenticodeSignature -FilePath "<path-to-binary.exe>" -Certificate $cert
     ```

3. **Privacy & Anonymity in Code and Documentation**:
   - Avoid committing personal usernames, user directories (`C:\Users\<username>`), or real names (`Alex Smith, Jane Doe` placeholders instead) in public repositories, commit messages, or tool descriptions.
