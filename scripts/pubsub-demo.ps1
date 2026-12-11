param(
    [string] $ActionUrl = 'http://127.0.0.1:8081',
    [string] $WorkerLog = (Join-Path $PSScriptRoot '..\.tools\pubsub-worker.log'),
    [string] $TransactionId = ('pubsub-demo-' + [guid]::NewGuid().ToString('N'))
)

$ErrorActionPreference = 'Stop'
$logPath = (Resolve-Path -LiteralPath $WorkerLog).Path
$goDirectory = Join-Path $PSScriptRoot '..\fraud-detection'

function Publish-AndWait([string] $Body, [string] $TransactionId) {
    Push-Location $goDirectory
    try {
        $messageId = $Body | go run . pubsub-publish
        if ($LASTEXITCODE -ne 0 -or -not $messageId) {
            throw 'The demo transaction could not be published.'
        }
    }
    finally {
        Pop-Location
    }

    $entry = "processed Pub/Sub message $messageId for $($TransactionId):"
    $deadline = (Get-Date).AddSeconds(30)
    while ((Get-Date) -lt $deadline) {
        if (Select-String -LiteralPath $logPath -Pattern $entry -SimpleMatch -Quiet) {
            return $messageId
        }
        Start-Sleep -Milliseconds 250
    }
    throw "The worker did not report processing Pub/Sub message $messageId. Check $logPath."
}

$body = ConvertTo-Json -Compress -InputObject @{
    transactionId = $TransactionId
    amountCents = 150000
    billingCountry = 'ES'
    purchaseCountry = 'US'
    newDevice = $true
}
$reviewUrl = "$ActionUrl/decisions/$TransactionId/review"

$firstMessage = Publish-AndWait $body $TransactionId
$original = Invoke-RestMethod -Uri $reviewUrl -TimeoutSec 5
if ($original.decision.outcome -ne 'BLOCK' -or
    $original.decision.reasons -notcontains 'GRADIENT_BOOSTING' -or
    $null -eq $original.modelScore.threshold -or
    $original.modelScore.probability -lt $original.modelScore.threshold) {
    throw 'Expected gradient boosting to block the demo purchase and Spring Boot to save the model cutoff.'
}

$secondMessage = Publish-AndWait $body $TransactionId
$afterRetry = Invoke-RestMethod -Uri $reviewUrl -TimeoutSec 5
if ($firstMessage -eq $secondMessage -or
    (ConvertTo-Json $original -Depth 6 -Compress) -cne (ConvertTo-Json $afterRetry -Depth 6 -Compress)) {
    throw 'Expected two Pub/Sub messages and the same original decision record.'
}

Write-Output "Processed Pub/Sub messages $firstMessage and $secondMessage for transaction $TransactionId."
Write-Output "Spring Boot kept one BLOCK decision with risk score $($original.decision.riskScore)/100."
