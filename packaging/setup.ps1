# typed 설치 도우미
# setup.cmd를 더블클릭하면 이 스크립트가 실행된다. Windows PowerShell 5.1에서도 동작한다.
# 하는 일: API 키를 사용자 환경변수에 저장 → 시작 메뉴 바로가기 → (선택) 로그인 시 자동 실행 → typed 실행

$ErrorActionPreference = 'Stop'
$here = Split-Path -Parent $MyInvocation.MyCommand.Path
$exe = Join-Path $here 'typed.exe'

function Read-Secret([string]$prompt) {
    $secure = Read-Host -Prompt $prompt -AsSecureString
    $ptr = [Runtime.InteropServices.Marshal]::SecureStringToBSTR($secure)
    try { return [Runtime.InteropServices.Marshal]::PtrToStringBSTR($ptr).Trim() }
    finally { [Runtime.InteropServices.Marshal]::ZeroFreeBSTR($ptr) }
}

function Save-Key([string]$name, [string]$value) {
    [Environment]::SetEnvironmentVariable($name, $value, 'User')
    Set-Item -Path "env:$name" -Value $value
}

function New-Shortcut([string]$path) {
    $shell = New-Object -ComObject WScript.Shell
    $lnk = $shell.CreateShortcut($path)
    $lnk.TargetPath = $exe
    $lnk.WorkingDirectory = $here
    $lnk.Description = 'typed 음성 입력'
    $lnk.Save()
}

Write-Host ''
Write-Host '=== typed 설치 ===' -ForegroundColor Cyan
Write-Host ''

if (-not (Test-Path $exe)) {
    Write-Host "typed.exe를 찾을 수 없습니다: $exe" -ForegroundColor Red
    Write-Host '압축을 푼 폴더 안에서 setup.cmd를 실행하세요.'
    exit 1
}

# 인터넷에서 받은 파일 표시를 지워 실행 때마다 경고가 뜨지 않게 한다.
Get-ChildItem -Path $here -File | Unblock-File -ErrorAction SilentlyContinue

# 1. Deepgram 키 (필수)
$existing = [Environment]::GetEnvironmentVariable('DEEPGRAM_API_KEY', 'User')
if ($existing) {
    Write-Host 'Deepgram 키가 이미 저장되어 있습니다. 바꾸려면 새 키를 붙여넣고, 그대로 두려면 Enter를 누르세요.'
} else {
    Write-Host 'Deepgram API 키가 필요합니다. https://console.deepgram.com 에서 발급받으세요.'
}
$key = Read-Secret 'Deepgram API 키 (입력 내용은 화면에 보이지 않습니다)'
if ($key) {
    Save-Key 'DEEPGRAM_API_KEY' $key
    Write-Host '  저장했습니다.' -ForegroundColor Green
} elseif (-not $existing) {
    Write-Host 'Deepgram 키 없이는 typed를 쓸 수 없습니다. 키를 받은 뒤 setup.cmd를 다시 실행하세요.' -ForegroundColor Yellow
    exit 1
}

# 2. Gemini 키 (선택)
Write-Host ''
Write-Host '(선택) Gemini API 키를 넣으면 말버릇 제거 등 문장 교정을 합니다. https://aistudio.google.com 에서 무료로 발급됩니다.'
$gkey = Read-Secret 'Gemini API 키 (건너뛰려면 Enter)'
if ($gkey) {
    Save-Key 'GEMINI_API_KEY' $gkey
    Write-Host '  저장했습니다.' -ForegroundColor Green
}

# 3. 바로가기
$programs = [Environment]::GetFolderPath('Programs')
New-Shortcut (Join-Path $programs 'typed.lnk')
Write-Host ''
Write-Host '시작 메뉴에 typed 바로가기를 만들었습니다.' -ForegroundColor Green

$answer = Read-Host 'Windows에 로그인할 때 typed를 자동으로 실행할까요? (y/N)'
$startupLink = Join-Path ([Environment]::GetFolderPath('Startup')) 'typed.lnk'
if ($answer -match '^(y|yes|ㅛ|예|네)$') {
    New-Shortcut $startupLink
    Write-Host '  자동 실행을 켰습니다.' -ForegroundColor Green
} elseif (Test-Path $startupLink) {
    Remove-Item $startupLink
    Write-Host '  자동 실행을 껐습니다.'
}

# 4. 실행
Get-Process typed -ErrorAction SilentlyContinue | Stop-Process -Force
Start-Process -FilePath $exe -WorkingDirectory $here
Write-Host ''
Write-Host 'typed를 실행했습니다. 작업 표시줄 오른쪽 트레이에 아이콘이 생깁니다.' -ForegroundColor Cyan
Write-Host '오른쪽 Ctrl을 눌렀다 떼면 받아쓰기가 시작되고, 한 번 더 누르면 멈춥니다.'
Write-Host ''
Read-Host '창을 닫으려면 Enter를 누르세요'
