param(
    [string] $FraudUrl = 'http://127.0.0.1:8080',
    [string] $ActionUrl = 'http://127.0.0.1:8081'
)

$ErrorActionPreference = 'Stop'

function Send-Transaction([hashtable] $Transaction) {
    $body = ConvertTo-Json -InputObject $Transaction -Compress
    Invoke-RestMethod -Uri "$FraudUrl/transactions" -Method Post -ContentType 'application/json' -Body $body
}

$runId = [guid]::NewGuid().ToString('N')
$routine = @{
    transactionId = "routine-$runId"
    amountCents = 2500
    billingCountry = 'ES'
    purchaseCountry = 'ES'
    newDevice = $false
}
$suspicious = @{
    transactionId = "suspicious-$runId"
    amountCents = 150000
    billingCountry = 'ES'
    purchaseCountry = 'US'
    newDevice = $true
}

$approval = Send-Transaction $routine
if ($approval.outcome -ne 'APPROVE' -or $approval.riskScore -ne 0) {
    throw 'Expected the routine purchase to be approved with score 0.'
}

$block = Send-Transaction $suspicious
if ($block.outcome -ne 'BLOCK' -or $block.riskScore -ne 100 -or $block.reasons.Count -ne 3) {
    throw 'Expected the suspicious purchase to be blocked with score 100 and three reasons.'
}

$lookup = Invoke-RestMethod -Uri "$ActionUrl/decisions/$($suspicious.transactionId)"
$retry = Send-Transaction $suspicious
if ($lookup.outcome -ne $block.outcome -or $lookup.riskScore -ne $block.riskScore -or
    $retry.outcome -ne $block.outcome -or $retry.riskScore -ne $block.riskScore) {
    throw 'Lookup and retry must return the original decision.'
}

$conflict = $suspicious.Clone()
$conflict.amountCents = 2500
try {
    Send-Transaction $conflict | Out-Null
    throw 'Expected a conflict for a reused ID with different transaction details.'
}
catch {
    if ($null -eq $_.Exception.Response -or [int] $_.Exception.Response.StatusCode -ne 409) {
        throw
    }
}

$approval, $block | Select-Object transactionId, outcome, riskScore, reasons | Format-Table -AutoSize
Write-Output 'Verified approval, block, decision lookup, identical retry, and HTTP 409 for conflicting retry.'
