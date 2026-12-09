# my TaskComplete hook: keeps the payload
$payload = [Console]::In.ReadToEnd()
Set-Content -NoNewline -Path (Join-Path $env:CLINE_TEST_OUT "user.json") -Value $payload
exit 0
