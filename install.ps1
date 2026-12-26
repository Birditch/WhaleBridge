# 鲸桥 WhaleBridge 的 Windows 安装脚本：把 whale 装到你的用户目录，不需要管理员权限。
#
#   irm https://raw.githubusercontent.com/Birditch/WhaleBridge/main/install.ps1 | iex
#
# 指定版本：
#   & ([scriptblock]::Create((irm https://raw.githubusercontent.com/Birditch/WhaleBridge/main/install.ps1))) -Version v0.4.0
#
# 可选环境变量：
#   WHALE_VERSION=v0.4.0      指定版本，与 -Version 相同
#   WHALE_NO_PATH=1           不改动用户的 PATH
#   WHALE_RELEASES=https://…  从发布页的镜像下载，签名照样核对
#
# For Windows PowerShell 5.1 and PowerShell 7. What the checks prove:
#
#   SHA-256     The program arrived whole. SHA256SUMS comes from the same place as the
#               program, so this says nothing about who made either.
#   Signature   SHA256SUMS was signed with the project's release key. This catches files
#               replaced on the release page. The public key is written in this script, so it
#               is worth as much as the script, that is, as the main branch. It needs an
#               ssh-keygen that knows "-Y verify", which Windows brings as the optional
#               feature OpenSSH Client. Without one the script says so and goes on.
#   Version     The program says it is the version that was asked for, so that an old release
#               cannot pass for a new one.
#
# This installs for one user, and therefore without a background service: a service of the machine
# must not run a program that a user can replace, and whale refuses to register one. The .msi, which
# installs into Program Files, is the way to get the service.
#
# The program carries no Authenticode signature. Nothing here changes the execution policy,
# Defender, SmartScreen or the firewall.
#
# The file has no byte order mark, which "irm | iex" would trip over. Windows PowerShell 5.1
# therefore misreads the Chinese when it runs a saved copy: use the commands above, or PowerShell 7.
param([string]$Version = $env:WHALE_VERSION)

function Get-WhaleArch([string]$Machine) {
    switch ($Machine) {
        'AMD64' { return 'amd64' }
        'ARM64' { return 'arm64' }
        default { throw "不支持的处理器架构 $Machine" }
    }
}

# The architecture of the computer, not of this process, which may be translated.
function Get-MachineArch {
    $key = 'HKLM:\SYSTEM\CurrentControlSet\Control\Session Manager\Environment'
    $machine = (Get-ItemProperty -Path $key -Name PROCESSOR_ARCHITECTURE -ErrorAction SilentlyContinue).PROCESSOR_ARCHITECTURE
    if (-not $machine) { $machine = $env:PROCESSOR_ARCHITEW6432 }
    if (-not $machine) { $machine = $env:PROCESSOR_ARCHITECTURE }
    return $machine
}

function Test-WhaleVersion([string]$Text) {
    return $Text -cmatch '\A(0|[1-9][0-9]{0,5})(\.(0|[1-9][0-9]{0,5})){2}(-rc\.[1-9][0-9]{0,3})?\z'
}

# Whether version A comes before B. A pre-release comes before the version it leads up to.
function Test-Older([string]$A, [string]$B) {
    $x, $m = $A -split '-rc\.'
    $y, $n = $B -split '-rc\.'
    if ([version]$x -ne [version]$y) { return [version]$x -lt [version]$y }
    if (-not $m) { $m = [int]::MaxValue }
    if (-not $n) { $n = [int]::MaxValue }
    return [int]$m -lt [int]$n
}

# The digest a SHA256SUMS lists for a file.
function Get-ListedHash([string]$Sums, [string]$Name) {
    foreach ($line in $Sums -split "`r?`n") {
        if ($line -cmatch '\A([0-9a-f]{64}) [ *](?:\./)?(\S+)\z' -and $Matches[2] -ceq $Name) { return $Matches[1] }
    }
    throw "校验文件里没有 $Name"
}

# Not Get-FileHash: a Windows PowerShell 5.1 that was started from within PowerShell 7 looks for it in
# the modules of the latter and does not find it.
function Get-Sha256([string]$Path) {
    $stream = [IO.File]::OpenRead($Path)
    $sha = [Security.Cryptography.SHA256]::Create()
    try { return [BitConverter]::ToString($sha.ComputeHash($stream)).Replace('-', '') } finally { $sha.Dispose(); $stream.Close() }
}

function Get-WhaleFile([string]$Uri, [string]$OutFile) {
    for ($try = 1; ; $try++) {
        try {
            $resp = Invoke-WebRequest -Uri $Uri -OutFile $OutFile -UseBasicParsing -TimeoutSec 60 -PassThru
            if ($Uri -cmatch '\Ahttps://' -and $resp.BaseResponse) {
                if ($resp.BaseResponse.PSObject.Properties['ResponseUri']) { $final = $resp.BaseResponse.ResponseUri }
                elseif ($resp.BaseResponse.PSObject.Properties['RequestMessage'] -and $resp.BaseResponse.RequestMessage) { $final = $resp.BaseResponse.RequestMessage.RequestUri }
                else { $final = $null }
                if ($final -and $final.Scheme -cne 'https') {
                    Remove-Item -LiteralPath $OutFile -Force -ErrorAction SilentlyContinue
                    throw "下载被重定向到非 HTTPS 地址（$($final.Scheme)），已拒绝"
                }
            }
            return $resp
        } catch {
            if ($_.Exception.Message -like '*非 HTTPS 地址*') { throw }
            $status = 0
            if ($_.Exception.PSObject.Properties['Response'] -and $_.Exception.Response) { $status = [int]$_.Exception.Response.StatusCode }
            if ($try -ge 4 -or ($status -ge 400 -and $status -lt 500 -and $status -ne 408 -and $status -ne 429)) {
                throw "没有下载到 ${Uri}：$($_.Exception.Message)"
            }
            Start-Sleep -Seconds (2 * $try)
        }
    }
}

# The page of the latest release redirects to an address that names it. Pre-releases are never it.
function Get-LatestTag([string]$Releases, [string]$Scratch) {
    $answer = (Get-WhaleFile "$Releases/latest" $Scratch).BaseResponse
    if ($answer.PSObject.Properties['ResponseUri']) { $at = $answer.ResponseUri } else { $at = $answer.RequestMessage.RequestUri }
    return $at.AbsolutePath.Split('/')[-1]
}

# Checks SHA256SUMS in a directory. Returns what to tell the person, throws when it is wrong.
function Test-WhaleSignature([string]$Directory, [string]$Signers) {
    $tool = Get-Command ssh-keygen -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
    if (-not $tool) { return '签名：没有核对，因为这台电脑上没有 ssh-keygen（Windows 的可选功能“OpenSSH 客户端”）。只核对了 SHA-256，它只能说明下载完整。' }
    [IO.File]::WriteAllText((Join-Path $Directory 'allowed_signers'), "$Signers`n", (New-Object Text.UTF8Encoding $false))
    # Through cmd, because its "<" hands over the file byte for byte. PowerShell itself would decode it
    # and write it anew. sh takes its place where the tests run without Windows.
    $line = 'ssh-keygen -Y verify -f allowed_signers -I whalebridge-release -n whalebridge-release -s SHA256SUMS.sig < SHA256SUMS > verdict 2>&1'
    Push-Location -LiteralPath $Directory
    try {
        if ($env:ComSpec) { & $env:ComSpec /d /c $line } else { & sh -c $line }
        $code = $LASTEXITCODE
    } finally { Pop-Location }
    if ($code -eq 0) { return '签名：有效，SHA256SUMS 由鲸桥的发布密钥签署。' }
    $said = "$(Get-Content -LiteralPath (Join-Path $Directory 'verdict') -Raw)".Trim()
    # An old one names the option it does not know. Any other answer is a refusal.
    if ($said -match '(unknown|illegal) option -- ') { return '签名：没有核对，因为这台电脑上的 ssh-keygen 太旧，不支持 -Y verify。只核对了 SHA-256，它只能说明下载完整。' }
    throw "发布签名无效，文件可能被替换过，没有安装。ssh-keygen 的回答：$said"
}

function Get-ProgramVersion([string]$Path) {
    # All of the output before the first line of it: Select-Object -First ends a pipeline early, and
    # then the program's exit code is never recorded.
    try { $lines = & $Path version 2>$null } catch { return $null }
    $said = $lines | Select-Object -First 1
    if ($LASTEXITCODE -eq 0 -and $said -cmatch '\AWhaleBridge (\S+)') { return $Matches[1] }
    return $null
}

# What a package manager left beside a program it owns, and the command that updates it.
function Get-Keeper([string]$Path) {
    $marker = Join-Path (Split-Path $Path) 'managed'
    if (-not (Test-Path -LiteralPath $marker -PathType Leaf)) { return $null }
    switch ("$(Get-Content -LiteralPath $marker -TotalCount 1)".Trim()) {
        'msi' { return '安装新版本的 .msi' }
        'scoop' { return 'scoop update whalebridge' }
        default { return '安装它的那个包管理器' }
    }
}

# The PATH of the user as it is stored, with its variables unexpanded, and put back the same way.
function Get-UserPath {
    $key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment')
    if (-not $key) { return '' }
    try { return [string]$key.GetValue('Path', '', [Microsoft.Win32.RegistryValueOptions]::DoNotExpandEnvironmentNames) } finally { $key.Close() }
}

function Set-UserPath([string]$Value) {
    $key = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey('Environment')
    try { $key.SetValue('Path', $Value, [Microsoft.Win32.RegistryValueKind]::ExpandString) } finally { $key.Close() }
    # Tells running programs that the environment has changed. The variable does not exist.
    [Environment]::SetEnvironmentVariable('WHALE_INSTALL_REFRESH', $null, 'User')
}

# The new value of PATH, or nothing when the directory is in it already.
function Add-ToPath([string]$Current, [string]$Directory) {
    foreach ($entry in $Current -split ';') {
        if ($entry -and [Environment]::ExpandEnvironmentVariables($entry).TrimEnd('\') -eq $Directory.TrimEnd('\')) { return $null }
    }
    return (@($Current.TrimEnd(';'), $Directory) | Where-Object { $_ }) -join ';'
}

# Puts $Fresh in the place of $Target, tries it there, and puts the old one back when it does not run.
# A program that is running can be renamed on Windows, but not deleted: its file goes the next time.
function Switch-Program([string]$Fresh, [string]$Target, [string]$Expected) {
    $kept = "$Target.old"
    Remove-Item -LiteralPath $kept -Force -ErrorAction SilentlyContinue
    if (Test-Path -LiteralPath $kept) { $kept = "$Target.$([Guid]::NewGuid().ToString('N')).old" }
    $had = Test-Path -LiteralPath $Target
    if ($had) { [IO.File]::Replace($Fresh, $Target, $kept) } else { [IO.File]::Move($Fresh, $Target) }
    if ((Get-ProgramVersion $Target) -cne $Expected) {
        if ($had) {
            [IO.File]::Replace($kept, $Target, $Fresh)
            Remove-Item -LiteralPath $Fresh -Force -ErrorAction SilentlyContinue
            throw '新程序装好后不能运行，已经换回原来的版本'
        }
        Remove-Item -LiteralPath $Target -Force
        throw '新程序装好后不能运行，已经删除'
    }
    Get-ChildItem -LiteralPath (Split-Path $Target) -Filter "$(Split-Path $Target -Leaf).*old" |
        Remove-Item -Force -ErrorAction SilentlyContinue
}

function Install-WhaleBridge([string]$Wanted) {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue' # drawing it makes 5.1 many times slower
    $releases = 'https://github.com/Birditch/WhaleBridge/releases'
    # The release key, as in packaging/allowed_signers.
    $signers = 'whalebridge-release namespaces="whalebridge-release" ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIFtKTZ6+7f3Tzv2TEbaQZ/a3rzz5sEzNe2ZdOd7u7841'
    # The first version whose SHA256SUMS is signed, which is also the first with the commands
    # of 0.4. It is a candidate: those are held to their signature like the version they lead up to.
    $signedSince = '0.4.0-rc.1'

    if (-not $env:LOCALAPPDATA) { throw '这个脚本只用于 Windows。macOS 和 Linux 请用 install.sh' }
    if ($env:WHALE_RELEASES) { $releases = $env:WHALE_RELEASES.TrimEnd('/') }
    if ($releases -notmatch '\Ahttps://' -and $releases -notmatch '\Ahttp://(127\.0\.0\.1|localhost):\d+\z') { throw 'WHALE_RELEASES 必须是 https:// 地址' }
    if ($PSVersionTable.PSVersion.Major -lt 6) {
        [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    }
    $arch = Get-WhaleArch (Get-MachineArch)
    $file = "whalebridge-windows-$arch.exe"
    $dir = Join-Path (Join-Path $env:LOCALAPPDATA 'Programs') 'WhaleBridge'
    $target = Join-Path $dir 'whale.exe'

    # An installation somebody else looks after is left alone.
    $known = @(Get-Command whale -CommandType Application -All -ErrorAction SilentlyContinue | ForEach-Object { $_.Source })
    if ($env:ProgramFiles) { $known += Join-Path (Join-Path $env:ProgramFiles 'WhaleBridge') 'whale.exe' }
    foreach ($path in @($known) + $target) {
        if (-not (Test-Path -LiteralPath $path)) { continue }
        $keeper = Get-Keeper $path
        if ($keeper) { throw "鲸桥已由包管理器安装在 $path，不会覆盖它。请这样更新：$keeper" }
        if ($path -ne $target) { Write-Host "注意：PATH 里还有一个 $path。装完以后运行的是 PATH 里靠前的那一个。" }
    }
    $have = $null
    if (Test-Path -LiteralPath $target) {
        $have = Get-ProgramVersion $target
        if ($have) { Write-Host "已有的安装：$target，版本 $have" } else { Write-Host "已有的安装：$target，不能运行，将会替换" }
    }

    $tmp = Join-Path ([IO.Path]::GetTempPath()) ('whale-' + [Guid]::NewGuid().ToString('N'))
    $fresh = Join-Path $dir ('whale-' + [Guid]::NewGuid().ToString('N') + '.exe')
    New-Item -ItemType Directory -Path $tmp | Out-Null
    try {
        if ($Wanted) { $tag = $Wanted } else { $tag = Get-LatestTag $releases (Join-Path $tmp 'latest') }
        $number = $tag -replace '\Av', ''
        $tag = "v$number"
        if (-not (Test-WhaleVersion $number)) { throw "版本 $tag 不对，应当像 v0.4.0" }
        if (-not $Wanted -and (Test-Older $number $signedSince)) {
            throw "最新版本 $tag 早于首个签名版本 v${signedSince}，拒绝自动降级安装。如确需安装旧版本，请用 -Version $tag"
        }

        if (-not $Wanted -and $have -and $have -ceq $number) {
            Write-Host "已经是最新的稳定版本 $number，没有重新下载。"
        } elseif (-not $Wanted -and $have -and (Test-WhaleVersion $have) -and (Test-Older $number $have)) {
            Write-Host "已安装的 $have 比最新的稳定版本 $number 还新，没有改动。确实要换成旧版本，请用 -Version $tag。"
        } else {
            Write-Host "正在下载鲸桥 $number（$file）…"
            $sums = Join-Path $tmp 'SHA256SUMS'
            Get-WhaleFile "$releases/download/$tag/SHA256SUMS" $sums | Out-Null
            if (Test-Older $number $signedSince) {
                Write-Host "签名：没有核对。$tag 发布时还没有签名，只核对了 SHA-256。"
            } else {
                # A version that has to have a signature is not installed without one.
                Get-WhaleFile "$releases/download/$tag/SHA256SUMS.sig" "$sums.sig" | Out-Null
                Write-Host (Test-WhaleSignature $tmp $signers)
            }
            New-Item -ItemType Directory -Path $dir -Force | Out-Null
            Get-WhaleFile "$releases/download/$tag/$file" $fresh | Out-Null
            if ((Get-Sha256 $fresh) -ne (Get-ListedHash ([IO.File]::ReadAllText($sums)) $file)) {
                throw '文件校验不一致，下载可能不完整，请重试'
            }
            Write-Host 'SHA-256：一致。'
            $says = Get-ProgramVersion $fresh
            if (-not $says) { throw '下载的程序不能在这台电脑上运行，没有改动已有的安装' }
            if ($says -cne $number) { throw "下载的程序说自己是 $says，不是 $number，没有安装" }
            Switch-Program $fresh $target $number
            Write-Host "已安装 $target，版本 $number"
            $have = $number
        }
    } finally {
        Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction SilentlyContinue
        if (Test-Path -LiteralPath $fresh) { Remove-Item -LiteralPath $fresh -Force -ErrorAction SilentlyContinue }
    }

    if (-not $env:WHALE_NO_PATH) {
        $path = Add-ToPath (Get-UserPath) $dir
        if ($path) {
            Set-UserPath $path
            Write-Host "已把 $dir 加入你的用户 PATH。新开的终端里可以直接用 whale。"
        }
        if (Add-ToPath $env:Path $dir) { $env:Path = "$env:Path;$dir" }
    }
    Write-Host ''
    if (Test-Older $have $signedSince) {
        Write-Host "这个版本的用法见 https://github.com/Birditch/WhaleBridge/tree/v$have"
        Write-Host "卸载：删除目录 $dir，并从用户 PATH 里去掉它"
        return
    }
    Write-Host '下一步，登录并保持连接：'
    Write-Host '  whale --user login'
    Write-Host '  whale --user daemon    连接只在它运行期间有效'
    Write-Host '这种安装没有后台服务，不会开机自动连接：Windows 服务不能运行用户目录里的程序。'
    Write-Host "需要后台服务时，请改用 $releases 上的 .msi 安装包，再在管理员终端里运行 whale --system login。"
    Write-Host '卸载：whale --user uninstall'
}

# On the last line: a download of this script that breaks off does nothing.
Install-WhaleBridge $Version
