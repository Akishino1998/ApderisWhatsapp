# PowerShell 7.2+. Capture the returned key in a private variable.
param(
    [Parameter(Mandatory)]
    [ValidatePattern('\A[a-zA-Z0-9_-]{1,64}\z')]
    [string]$Name
)
$ErrorActionPreference = 'Stop'
$key = 'owafs_' + [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
$hash = [Convert]::ToHexString([Security.Cryptography.SHA256]::HashData([Text.Encoding]::ASCII.GetBytes($key)))
$sql = "INSERT INTO gateway.applications(name, key_hash) VALUES (:'app', decode(:'digest', 'hex'));"
$sql | docker compose exec -T postgres psql -Xq -v ON_ERROR_STOP=1 -U owafs_admin -d owafs -v "app=$Name" -v "digest=$hash" | Out-Null
if ($LASTEXITCODE -ne 0) { throw 'Pendaftaran aplikasi gagal. Periksa migrasi dan nama aplikasi.' }
return $key
