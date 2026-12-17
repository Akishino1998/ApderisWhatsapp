# Run from the project root with PowerShell 7.2+ and Docker Desktop.
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$project = 'owafs-test-' + [guid]::NewGuid().ToString('N')
function Assert-Result($condition, $message) {
    if (!$condition) { throw $message }
}
function Invoke-Database([string]$sql) {
    $rows = docker compose exec -T postgres psql -XqAt -v ON_ERROR_STOP=1 -U owafs_admin -d owafs -c $sql
    Assert-Result ($LASTEXITCODE -eq 0) 'SQL verification failed'
    return $rows
}
function Assert-Probe($path, $code, $status) {
    $response = Invoke-WebRequest "$origin/$path" -SkipHttpErrorCheck -TimeoutSec 6
    $value = ($response.Content | ConvertFrom-Json).status
    Assert-Result ($response.StatusCode -eq $code -and $value -ceq $status) "$path returned $($response.StatusCode) $value"
}
function Get-Migrations {
    $rows = Invoke-Database 'SELECT version, checksum, installed_on FROM public.flyway_schema_history WHERE success ORDER BY installed_rank'
    $versions = @($rows | ForEach-Object { ($_ -split '\|')[0] })
    $files = Get-ChildItem ./db/migrations/V*.sql | Sort-Object { [int]($_.BaseName -split '__')[0].Substring(1) }
    $expected = $files | ForEach-Object { ($_.BaseName -split '__')[0].Substring(1) }
    Assert-Result ($versions.Count -ge 2 -and ($versions -join ',') -ceq ($expected -join ',')) 'Unexpected migration history'
    return ($rows -join ';')
}
function Invoke-Tenant($key, $path, $body, $expected) {
    $headers = @{}
    if ($key) { $headers['X-API-Key'] = $key }
    $method = if ($body) { 'PUT' } else { 'GET' }
    $res = Invoke-WebRequest "$base/$path" -Method $method -Headers $headers -Body $body -ContentType 'application/json' -SkipHttpErrorCheck -TimeoutSec 10
    $requestID = $res.Headers['X-Request-ID'][0]
    Assert-Result ($requestID -match '^[A-Za-z0-9_-]{1,128}$') 'Invalid request ID'
    Write-Host "$method tenant HTTP $($res.StatusCode) request_id=$requestID"
    Assert-Result ($res.StatusCode -eq $expected) "Expected $expected, got $($res.StatusCode)"
    $data = $res.Content | ConvertFrom-Json
    if ($expected -ne 200) {
        Assert-Result ($data.request_id -ceq $requestID) 'Wrong request ID'
        $codes = @{401='invalid_api_key';404='tenant_not_found';422='invalid_request';503='database_unavailable'}
        Assert-Result ($data.code -ceq $codes[$expected]) 'Unexpected error code'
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
    $env:OWAFS_PORT = '0'
    $env:OWAFS_DB_PORT = '0'
    $env:OWAFS_DB_PASSWORD = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
    $env:OWAFS_APP_PASSWORD = [Convert]::ToHexString([Security.Cryptography.RandomNumberGenerator]::GetBytes(32))
    docker compose up -d --build --wait --wait-timeout 120 gateway
    Assert-Result ($LASTEXITCODE -eq 0) 'Startup failed'
    $binding = docker compose port gateway 8080
    Assert-Result ($LASTEXITCODE -eq 0 -and $binding -match '^127\.0\.0\.1:[1-9]\d*$') 'Missing loopback port'
    $origin = "http://$binding"
    $base = "$origin/v1/tenants"
    Assert-Probe healthz 200 ok
    Assert-Probe readyz 200 ready
    $history = Get-Migrations
    Assert-Result ((Invoke-Database 'SELECT count(*) FROM gateway.applications') -eq '0') 'Expected a fresh database'
    $a = & ./deployments/new-application.ps1 -Name test-a
    $b = & ./deployments/new-application.ps1 -Name test-b
    $path = 'by-external-id/128'
    $body = '{"name":"Synthetic-A"}'
    $null = Invoke-Tenant '' $path $body 401
    $null = Invoke-Tenant 'bad-key' $path $body 401
    $null = Invoke-Tenant $a $path '{"name":"x","application_id":"b"}' 422
    $null = Invoke-Tenant $a $path '{"name":"  "}' 422
    $null = Invoke-Tenant $a $path '{"name":"x"}{}' 422
    $null = Invoke-Tenant $a $path ($body + (' ' * 8192)) 422
    $null = Invoke-Tenant $a 'invalid-uuid' $null 422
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
    $zero = Invoke-Tenant $a 'by-external-id/0128' $body 200
    Assert-Result ($zero.external_id -ceq '0128' -and $zero.tenant_id -ne $first.tenant_id) 'Leading zero lost'
    $ids = 1..6 | ForEach-Object -Parallel {
        $response = Invoke-RestMethod "$using:base/by-external-id/130" -Method Put -Headers @{'X-API-Key'=$using:a} -ContentType 'application/json' -Body $using:body -TimeoutSec 10
        $response.tenant_id
    } -ThrottleLimit 6
    Assert-Result (@($ids).Count -eq 6 -and @($ids | Select-Object -Unique).Count -eq 1) 'Concurrent upsert mismatch'
    Assert-Result ((Invoke-Database 'SELECT count(*) FROM gateway.tenants') -eq '5') 'Unexpected tenant count'
    $default = Invoke-Database "SELECT max_accounts FROM gateway.entitlements WHERE application_id=(SELECT id FROM gateway.applications WHERE name='test-a') AND tenant_id='$($first.tenant_id)' AND version=0"
    Assert-Result ($default -eq '1') 'Missing default account quota'
    Get-Content -Raw ./tests/account-schema.sql | docker compose exec -T postgres psql -X -v ON_ERROR_STOP=1 -U owafs_admin -d owafs
    Assert-Result ($LASTEXITCODE -eq 0) 'Account schema constraints failed'
    $limitsUrl = "$base/$($first.tenant_id)/entitlements"
    $headers = @{'X-API-Key'=$a}
    $limits = @{version=1; max_accounts=3; media_bytes=1024; message_days=30; media_days=7; effective_at='2026-01-01T00:00:00Z'} | ConvertTo-Json
    $response = Invoke-RestMethod $limitsUrl -Method Put -Headers $headers -ContentType 'application/json' -Body $limits
    Assert-Result ($response.version -eq 1 -and $response.max_accounts -eq 3 -and $response.media_bytes -eq 1024) 'Limits not saved'
    $replay = Invoke-RestMethod $limitsUrl -Method Put -Headers $headers -ContentType 'application/json' -Body $limits
    Assert-Result ($replay.version -eq 1) 'Limits replay failed'
    $conflict = Invoke-WebRequest $limitsUrl -Method Put -Headers $headers -ContentType 'application/json' -Body ($limits.Replace('"max_accounts": 3','"max_accounts": 2')) -SkipHttpErrorCheck
    Assert-Result ($conflict.StatusCode -eq 409) 'Conflicting version accepted'
    $downgrade = @{version=2; max_accounts=1; effective_at='2026-01-02T00:00:00Z'} | ConvertTo-Json
    $null = Invoke-RestMethod $limitsUrl -Method Put -Headers $headers -ContentType 'application/json' -Body $downgrade
    $deadline = Invoke-Database "SELECT downgrade_deadline >= created_at + interval '72 hours' FROM gateway.entitlements WHERE tenant_id='$($first.tenant_id)' AND version=2"
    Assert-Result ($deadline -eq 't') 'Downgrade grace period missing'
    $scheduled = @{version=3; max_accounts=2; effective_at='2099-01-01T00:00:00Z'} | ConvertTo-Json
    $null = Invoke-RestMethod $limitsUrl -Method Put -Headers $headers -ContentType 'application/json' -Body $scheduled
    $effective = Invoke-Database "SELECT version FROM gateway.entitlements WHERE tenant_id='$($first.tenant_id)' AND effective_at <= now() ORDER BY version DESC LIMIT 1"
    Assert-Result ($effective -eq '2') 'Future entitlement became effective early'
    $stale = Invoke-WebRequest $limitsUrl -Method Put -Headers $headers -ContentType 'application/json' -Body $downgrade -SkipHttpErrorCheck
    Assert-Result ($stale.StatusCode -eq 409) 'Stale version accepted'
    $cross = Invoke-WebRequest $limitsUrl -Method Put -Headers @{'X-API-Key'=$b} -ContentType 'application/json' -Body $downgrade -SkipHttpErrorCheck
    Assert-Result ($cross.StatusCode -eq 404) 'Cross-application limits accepted'
    Write-Output 'PASS 2A: account constraints, default quota, versioned limits and downgrade deadline'
    Write-Output 'PASS M1.2: stable tenant IDs, concurrent upsert and text IDs'

    docker compose run --rm -T migrate
    Assert-Result ($LASTEXITCODE -eq 0 -and (Get-Migrations) -ceq $history) 'Migration replay changed history'
    $gateway = docker compose ps -q gateway
    Assert-Result ($LASTEXITCODE -eq 0 -and $gateway) 'Gateway missing'
    $started = docker inspect --format '{{.State.StartedAt}}' $gateway
    Assert-Result ($LASTEXITCODE -eq 0 -and $started) 'Missing gateway start time'
    docker compose stop postgres
    Assert-Result ($LASTEXITCODE -eq 0) 'Database stop failed'
    Assert-Probe healthz 200 ok
    Assert-Probe readyz 503 unavailable
    $null = Invoke-Tenant $a $first.tenant_id $null 503
    docker compose up -d --force-recreate --wait --wait-timeout 90 postgres
    Assert-Result ($LASTEXITCODE -eq 0) 'Database restart failed'
    $readyDeadline = (Get-Date).AddSeconds(30)
    do {
        $probe = Invoke-WebRequest "$origin/readyz" -SkipHttpErrorCheck -TimeoutSec 6
        if ($probe.StatusCode -eq 200) { break }
        Start-Sleep -Seconds 1
    } while ((Get-Date) -lt $readyDeadline)
    Assert-Probe readyz 200 ready
    Assert-Result ((docker compose ps -q gateway) -eq $gateway) 'Gateway replaced during recovery'
    Assert-Result ((docker inspect --format '{{.State.StartedAt}}' $gateway) -eq $started) 'Gateway restarted during recovery'
    Assert-Result ((Get-Migrations) -ceq $history) 'Migration history lost'
    Assert-Result ((Invoke-Database 'SELECT count(*) FROM gateway.tenants') -eq '5') 'Tenant count changed'
    Assert-Result ((Invoke-Tenant $a $first.tenant_id $null 200).name -ceq 'Updated-A') 'Tenant not restored'
    Write-Output 'PASS M1.1: migration replay, outage, recovery and persistence'

    $quotaTenant = Invoke-Tenant $a 'by-external-id/quota-test' '{"name":"Quota"}' 200
    $reserveUrl = "$base/$($quotaTenant.tenant_id)/accounts"
    $results = 1..8 | ForEach-Object -Parallel {
        $response = Invoke-WebRequest $using:reserveUrl -Method Post -Headers @{
            'X-API-Key'=$using:a; 'Idempotency-Key'="request-$_"
        } -ContentType 'application/json' -Body '{"requested_by":"test-user"}' -SkipHttpErrorCheck
        $response.StatusCode
    } -ThrottleLimit 8
    Assert-Result (@($results | Where-Object { $_ -eq 201 }).Count -eq 1 -and
        @($results | Where-Object { $_ -eq 409 }).Count -eq 7) 'Concurrent quota exceeded'
    $headers = @{'X-API-Key'=$a; 'Idempotency-Key'='replay-key'}
    $replayUrl = "$base/$($first.tenant_id)/accounts"
    $body = '{"requested_by":"test-user"}'
    $created = Invoke-RestMethod $replayUrl -Method Post -Headers $headers -ContentType 'application/json' -Body $body
    $again = Invoke-RestMethod $replayUrl -Method Post -Headers $headers -ContentType 'application/json' -Body $body
    Assert-Result ($created.account_id -eq $again.account_id -and $created.reserved_until) 'Reservation replay changed'
    $changed = Invoke-WebRequest $replayUrl -Method Post -Headers $headers -ContentType 'application/json' -Body '{"requested_by":"other"}' -SkipHttpErrorCheck
    Assert-Result ($changed.StatusCode -eq 409) 'Changed reservation accepted'
    $headers['X-API-Key'] = $b
    $cross = Invoke-WebRequest $replayUrl -Method Post -Headers $headers -ContentType 'application/json' -Body $body -SkipHttpErrorCheck
    Assert-Result ($cross.StatusCode -eq 404) 'Cross-application reservation accepted'
    $pairUrl = "$replayUrl/$($created.account_id)/pairings"
    $pairHeaders = @{'X-API-Key'=$a; 'Idempotency-Key'='pairing-test'}
    $badPair = Invoke-WebRequest $pairUrl -Method Post -Headers $pairHeaders -ContentType 'application/json' -Body '{"requested_by":"test-user","method":"code","phone":"invalid"}' -SkipHttpErrorCheck
    Assert-Result ($badPair.StatusCode -eq 422) 'Invalid pairing phone accepted'
    $wrongActor = Invoke-WebRequest $pairUrl -Method Post -Headers $pairHeaders -ContentType 'application/json' -Body '{"requested_by":"other","method":"qr"}' -SkipHttpErrorCheck
    Assert-Result ($wrongActor.StatusCode -eq 404) 'Wrong pairing actor accepted'
    $missingPair = Invoke-WebRequest "$pairUrl/unknown" -Headers @{'X-API-Key'=$a;'X-Requested-By'='test-user'} -SkipHttpErrorCheck
    Assert-Result ($missingPair.StatusCode -eq 404) 'Unknown pairing accepted'

    $names = 'OWAFS_TEST_DB_ADDRESS','OWAFS_TEST_APP_A','OWAFS_TEST_APP_B','OWAFS_TEST_API_KEY','PATH'
    $testEnv = @{}
    foreach ($name in $names) { $testEnv[$name] = [Environment]::GetEnvironmentVariable($name) }
    try {
        $dbBinding = docker compose port postgres 5432
        Assert-Result ($LASTEXITCODE -eq 0 -and $dbBinding -match '^127\.0\.0\.1:[1-9]\d*$') 'Missing database port'
        $env:OWAFS_TEST_DB_ADDRESS = $dbBinding
        $env:OWAFS_TEST_API_KEY = $a
        $env:OWAFS_TEST_APP_A = Invoke-Database "SELECT id FROM gateway.applications WHERE name='test-a'"
        $env:OWAFS_TEST_APP_B = Invoke-Database "SELECT id FROM gateway.applications WHERE name='test-b'"
        if ($IsWindows -and (Test-Path .tools/go/bin/go.exe)) {
            $env:PATH = "$(Resolve-Path .tools/go/bin);$env:PATH"
        }
        go test -count=1 -run '^Test(ReservationLifecycle|DowngradeArchivesUnselectedAccounts)$' ./internal/account
        Assert-Result ($LASTEXITCODE -eq 0) 'Reservation lifecycle test failed'
        go test -count=1 -run '^TestSessionPersistence$' ./internal/whatsapp
        Assert-Result ($LASTEXITCODE -eq 0) 'WhatsApp session persistence test failed'
        go test -count=1 -run '^TestBrowserChatAndRevocation$' ./internal/chat
        Assert-Result ($LASTEXITCODE -eq 0) 'Browser chat and revocation test failed'
        go test -count=1 -run '^TestAuthenticatedSingleConnectionPool$' ./internal/httpapi
        Assert-Result ($LASTEXITCODE -eq 0) 'Single connection pool test failed'
    } finally {
        foreach ($name in $names) { [Environment]::SetEnvironmentVariable($name, $testEnv[$name]) }
    }
    Write-Output 'PASS 2B: concurrent quota, idempotency, verified activation, duplicate phone and expiry'

    $scope = Invoke-Database @'
SELECT set_config('gateway.application_id', id::text, true) FROM gateway.applications WHERE name='test-b';
SET LOCAL ROLE owafs_app;
SELECT string_agg(name, ',') FROM gateway.tenants WHERE external_id='128';
'@
    Assert-Result ($scope[1] -ceq 'Synthetic-B') 'RLS exposed a different application'
    $count = Invoke-Database "UPDATE gateway.applications SET enabled=false WHERE name='test-a'; SET ROLE owafs_app; SELECT count(*) FROM gateway.tenants;"
    Assert-Result ($count -eq '0') 'Unscoped rows visible'
    $null = Invoke-Tenant $a $path $body 401
    $logs = docker compose logs gateway | Out-String
    Assert-Result ($LASTEXITCODE -eq 0 -and $logs.Contains('http_request')) 'Missing request logs'
    Assert-Result (!$logs.Contains($a) -and !$logs.Contains($b) -and !$logs.Contains('Synthetic-') -and !$logs.Contains($first.tenant_id)) 'Sensitive log data'
    Write-Output 'PASS M1.3 (tenant): authentication, validation, isolation, RLS and logs'
} finally {
    try {
        docker compose -p $project down --volumes --rmi local
        Assert-Result ($LASTEXITCODE -eq 0) "Cleanup failed for $project"
    } finally {
        foreach ($name in $previous.Keys) {
            [Environment]::SetEnvironmentVariable($name, $previous[$name])
        }
    }
}
