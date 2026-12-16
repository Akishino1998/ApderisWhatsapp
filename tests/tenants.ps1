# Run from the project root with PowerShell 7.2+ and Docker Desktop.
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$project = 'owafs-test-' + [guid]::NewGuid().ToString('N')
$base = 'http://127.0.0.1:19082/v1/tenants'
function Assert-Result($condition, $message) {
    if (!$condition) { throw $message }
}
function Invoke-Tenant($key, $path, $body, $expected) {
    $headers = @{}
    if ($key) { $headers['X-API-Key'] = $key }
    $method = if ($body) { 'PUT' } else { 'GET' }
    $res = Invoke-WebRequest "$base/$path" -Method $method -Headers $headers -Body $body -ContentType 'application/json' -SkipHttpErrorCheck
    Assert-Result ($res.StatusCode -eq $expected) "Expected $expected, got $($res.StatusCode)"
    $data = $res.Content | ConvertFrom-Json
    if ($expected -ne 200) {
        Assert-Result ($data.request_id -eq $res.Headers['X-Request-ID'][0]) 'Wrong request ID'
        Assert-Result (@($data.PSObject.Properties).Count -eq 2) 'Unexpected error fields'
    }
    return $data
}
$previous = @{}
foreach ($name in 'COMPOSE_PROJECT_NAME','OWAFS_PORT','OWAFS_DB_PORT','OWAFS_DB_PASSWORD','OWAFS_APP_PASSWORD') {
    $previous[$name] = [Environment]::GetEnvironmentVariable($name)
}
try {
    $env:COMPOSE_PROJECT_NAME = $project
    $env:OWAFS_PORT = '19082'
    $env:OWAFS_DB_PORT = '25432'
    $env:OWAFS_DB_PASSWORD = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
    $env:OWAFS_APP_PASSWORD = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
    docker compose up -d --build --wait gateway
    Assert-Result ($LASTEXITCODE -eq 0) 'Startup failed'
    $a = & ./deployments/new-application.ps1 -Name test-a
    $b = & ./deployments/new-application.ps1 -Name test-b
    $path = 'by-external-id/128'
    $body = '{"name":"Synthetic-A"}'
    $null = Invoke-Tenant '' $path $body 401
    $null = Invoke-Tenant 'bad-key' $path $body 401
    $null = Invoke-Tenant $a $path '{"name":"x","application_id":"b"}' 422
    $null = Invoke-Tenant $a $path '{"name":"  "}' 422
    $first = Invoke-Tenant $a $path $body 200
    $repeat = Invoke-Tenant $a $path $body 200
    Assert-Result ($repeat.tenant_id -eq $first.tenant_id) 'Retry changed UUID'
    $branch = Invoke-Tenant $a 'by-external-id/129' $body 200
    Assert-Result ($branch.tenant_id -ne $first.tenant_id) 'Different stores share a UUID'
    $second = Invoke-Tenant $a $path '{"name":"Updated-A"}' 200
    $other = Invoke-Tenant $b $path '{"name":"Synthetic-B"}' 200
    Assert-Result ($first.tenant_id -eq $second.tenant_id -and $other.tenant_id -ne $first.tenant_id) 'M1.2 UUID mismatch'
    Assert-Result ($first.external_id -ceq '128') 'External ID changed'
    Assert-Result ((Invoke-Tenant $a $first.tenant_id $null 200).name -ceq 'Updated-A') 'Update lost'
    Assert-Result ((Invoke-Tenant $b $other.tenant_id $null 200).name -ceq 'Synthetic-B') 'Wrong owner'
    $null = Invoke-Tenant $b $first.tenant_id $null 404
    $null = Invoke-Tenant $a $other.tenant_id $null 404
    $sql = "UPDATE gateway.applications SET enabled=false WHERE name='test-a'; SET ROLE owafs_app; SELECT count(*) FROM gateway.tenants;"
    $count = docker compose exec -T postgres psql -XqAt -v ON_ERROR_STOP=1 -U owafs_admin -d owafs -c $sql
    Assert-Result ($LASTEXITCODE -eq 0 -and $count -eq '0') 'Unscoped rows visible'
    $null = Invoke-Tenant $a $path $body 401
    $logs = docker compose logs gateway | Out-String
    Assert-Result ($LASTEXITCODE -eq 0 -and $logs.Contains('http_request')) 'Missing request logs'
    Assert-Result (!$logs.Contains($a) -and !$logs.Contains($b) -and !$logs.Contains('Synthetic-') -and !$logs.Contains($first.tenant_id)) 'Sensitive log data'
    Write-Output 'PASS: authentication, validation, M1.2, M1.3 tenants, RLS and logs'
} finally {
    docker compose -p $project down --volumes --rmi local
    foreach ($name in $previous.Keys) {
        [Environment]::SetEnvironmentVariable($name, $previous[$name])
    }
}
