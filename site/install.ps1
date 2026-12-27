# The installer of tty1, the usr.games launcher, for Windows:
#
#   irm https://usr.games/install.ps1 | iex
#
# It downloads the newest release of tty1 from GitHub and keeps it only if the studio signed it:
# the signature of the release's manifest is checked with Windows' own ssh-keygen against the key
# below, then the archive against the manifest. Only then is anything unpacked, and tty1 goes in
# %LOCALAPPDATA%\Programs\tty1. KEYS.md in https://github.com/usrgames/usr.games says how to check
# a release by hand.
#
# It runs nothing it downloaded until every check has passed. If that folder is not on your PATH,
# it puts it there, on your own and not the whole machine's, and says so; tty1 uninstall takes it
# off. It changes no other setting of yours. In a terminal it ends by starting tty1.
#
# TTY1_RELEASES points it elsewhere for trying it out, as it does tty1. Nothing changes whose
# signature it accepts.
#
# Everything is in the one block that the last line closes. So a download cut short runs nothing,
# and no name in it stays behind in your window.
& {
    # The studio's root key, as https://usr.games/etc/allowed_signers publishes it. A test holds
    # the two equal.
    $root = 'release@usr.games cert-authority,namespaces="release@usr.games" ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIM1V4RRWS4toT6TmK1CmZxSfzferrpobAAyk58zOIjW7'

    # Where Windows keeps your own variables, PATH among them, under HKEY_CURRENT_USER.
    $variables = 'Environment'

    # Set in this block alone, whatever they are in your window.
    Set-StrictMode -Version 3
    $ErrorActionPreference = 'Stop'
    $PSNativeCommandUseErrorActionPreference = $false
    # PowerShell 5.1 spends most of a download drawing its progress.
    $ProgressPreference = 'SilentlyContinue'

    function Write-Line([string[]] $lines) {
        foreach ($line in $lines) { Write-Host $line }
    }

    # Invoke-Step runs a step, and where it fails stops everything with the words given.
    function Invoke-Step([string] $orElse, [scriptblock] $step) {
        try { & $step } catch { throw $orElse }
    }

    function Save-File([string] $from, [string] $to) {
        Invoke-Step "tty1 could not be downloaded from $from, so nothing was installed." {
            Invoke-WebRequest -UseBasicParsing -Uri $from -OutFile $to
        }
    }

    # Test-Entry says whether the folder is an entry of a PATH, however that writes it.
    function Test-Entry([string] $path, [string] $folder) {
        foreach ($entry in $path.Split(';')) {
            $full = [Environment]::ExpandEnvironmentVariables($entry).TrimEnd('\')
            if ($full.Equals($folder, 'OrdinalIgnoreCase')) { return $true }
        }
        return $false
    }

    # Add-Entry puts the folder first on your own PATH, keeps the rest of it as it is written, and
    # says whether it had to. tty1 uninstall looks for the entry in this form: a change to it is a
    # change to both.
    function Add-Entry([string] $folder) {
        $key = [Microsoft.Win32.Registry]::CurrentUser.CreateSubKey($variables)
        try {
            $path = $key.GetValue('Path', $null, 'DoNotExpandEnvironmentNames')
            $kind = 'ExpandString'
            if ($null -ne $path) { $kind = $key.GetValueKind('Path') }
            if (Test-Entry $path $folder) { return $false }
            if ($path) { $folder = "$folder;$path" }
            $key.SetValue('Path', $folder, $kind)
        } finally {
            $key.Dispose()
        }
        # Taking away a variable that is not there changes nothing, and has Windows tell every
        # program that the variables changed. A new terminal has the old PATH until it does.
        [Environment]::SetEnvironmentVariable('tty1 installer', [NullString]::Value, 'User')
        return $true
    }

    function Install-Tty1 {
        if (-not $env:LOCALAPPDATA) { throw 'LOCALAPPDATA is not set, so there is nowhere to put tty1.' }
        $releases = 'https://github.com/usrgames'
        if ($env:TTY1_RELEASES) { $releases = $env:TTY1_RELEASES.TrimEnd('/') }

        # A 32-bit PowerShell is told it is on a 32-bit processor, and the machine's own is beside
        # that. Windows 11 on ARM runs what is built for amd64.
        $processor = $env:PROCESSOR_ARCHITECTURE
        if ($env:PROCESSOR_ARCHITEW6432) { $processor = $env:PROCESSOR_ARCHITEW6432 }
        if ('AMD64', 'ARM64' -notcontains $processor) { throw "There is no build of tty1 for $processor processors." }

        # Sysnative is there for a 32-bit PowerShell alone, whose System32 is another folder, with
        # no ssh-keygen in it.
        $system = "$env:SystemRoot\Sysnative"
        if (-not (Test-Path -LiteralPath $system)) { $system = "$env:SystemRoot\System32" }
        $keygen = "$system\OpenSSH\ssh-keygen.exe"
        if (-not (Test-Path -LiteralPath $keygen)) {
            $keygen = 'ssh-keygen'
            if (-not (Get-Command $keygen -CommandType Application -ErrorAction Ignore)) {
                throw "tty1 is installed only once the studio's signature on it is checked, and that takes`n" +
                    "ssh-keygen, which Windows has as OpenSSH Client (Settings, Optional features).`n" +
                    'This machine has none, so nothing was installed.'
            }
        }
        if (-not (Test-Path -LiteralPath "$system\tar.exe")) { throw 'Installing tty1 takes tar, and this machine has none.' }

        $bin = $env:LOCALAPPDATA.TrimEnd('\') + '\Programs\tty1'
        $self = "$bin\tty1.exe"
        $id = Get-Random
        $new = "$bin\.tty1-new.$id.exe"
        $old = "$bin\.tty1-old.$id.exe"
        $tmp = [IO.Path]::GetTempPath() + "tty1-install.$id"
        try {
            Invoke-Step 'There is no room for a temporary folder, so nothing was installed.' {
                $null = New-Item -ItemType Directory -Path $tmp
            }
            Push-Location -LiteralPath $tmp
            try {
                $latest = "$releases/tty1/releases/latest/download"
                Save-File "$latest/manifest.json" 'manifest.json'
                Save-File "$latest/manifest.json.sig" 'manifest.json.sig'
                [IO.File]::WriteAllText("$tmp\allowed_signers", "$root`n")
                # cmd hands over the manifest to the byte, which PowerShell's own pipe does not. It is
                # in the files' own folder, so nothing in the name of that folder reaches it. And
                # since it stands between, ssh-keygen's words are read as well as its status. A 32-bit
                # PowerShell needs the 32-bit cmd, which alone sees Sysnative too.
                $said = & "$env:SystemRoot\System32\cmd.exe" /d /c "$keygen -Y verify -f allowed_signers -I release@usr.games -n release@usr.games -s manifest.json.sig < manifest.json 2>&1"
                if ($LASTEXITCODE -ne 0 -or "$said" -notlike 'Good "release@usr.games" signature *') {
                    throw "The release's signature is not the studio's, or this ssh-keygen cannot check it,`n" +
                        "so nothing was installed. ssh-keygen said:`n" + ($said -join "`n")
                }

                # The manifest is the studio's own words now, in the one shape its release workflow
                # writes. The studio signs other programs too, so it has to be tty1's.
                $flat = [IO.File]::ReadAllText("$tmp\manifest.json") -replace '[ \t\r\n]'
                $named = [regex]::Match($flat, '^\{"schema":1,"name":"tty1","version":"([^"]*)"')
                if (-not $named.Success) {
                    throw 'The release is signed by the studio, but not as a release of tty1, so nothing was installed.'
                }
                $version = $named.Groups[1].Value
                $archive = 'tty1_windows_amd64.tar.gz'
                $listed = [regex]::Match($flat, '\{"name":"tty1_windows_amd64\.tar\.gz","size":[0-9]+,"sha256":"([0-9a-f]{64})"')
                if (-not $listed.Success) { throw "tty1 $version has no build for Windows on amd64, so nothing was installed." }

                # The archive comes from the release the manifest names, not from whichever is
                # newest now.
                Save-File "$releases/tty1/releases/download/$version/$archive" $archive
                $hash = [Security.Cryptography.SHA256]::Create().ComputeHash([IO.File]::ReadAllBytes("$tmp\$archive"))
                if ([BitConverter]::ToString($hash).Replace('-', '') -ne $listed.Groups[1].Value) {
                    throw 'The archive downloaded is not the one the studio signed for, so nothing was installed.'
                }
                Invoke-Step 'The archive could not be unpacked, so nothing was installed.' {
                    $null = New-Item -ItemType Directory -Path "$tmp\unpacked"
                    & "$system\tar.exe" -xzf $archive -C unpacked
                    if ($LASTEXITCODE -ne 0) { throw }
                }
                if (-not [IO.File]::Exists("$tmp\unpacked\tty1.exe")) { throw 'The archive holds no tty1, so nothing was installed.' }
            } finally {
                Pop-Location
            }

            Invoke-Step "The folder $bin could not be made, so nothing was installed." { $null = [IO.Directory]::CreateDirectory($bin) }
            Invoke-Step "Nothing can be written in $bin, so nothing was installed." { [IO.File]::Copy("$tmp\unpacked\tty1.exe", $new) }
            # Tried before it takes the place of a tty1 that starts.
            $said = Invoke-Step ("tty1 $version could not start on this PC, so nothing was installed.`n" +
                "If Windows said it blocked the app, that is its Smart App Control.`n" +
                'The games also play in the browser, at https://usr.games') {
                & $new --version
                if ($LASTEXITCODE -ne 0) { throw }
            }
            # Windows replaces no program that is running, and does let it be renamed. The earlier tty1
            # is only moved aside until the new one is in its place.
            Invoke-Step "tty1 could not be put in $bin. An earlier tty1 there is as it was." {
                if ([IO.File]::Exists($self)) { [IO.File]::Move($self, $old) }
                [IO.File]::Move($new, $self)
            }
        } finally {
            # On every way out, Ctrl+C too: a tty1 moved aside for one that did not come goes back.
            if ([IO.File]::Exists($old) -and -not [IO.File]::Exists($self)) { [IO.File]::Move($old, $self) }
            # Windows may still hold for a moment a program that has just ended.
            for ($tries = 0; [IO.File]::Exists($new) -and $tries -lt 30; $tries++) {
                Remove-Item -LiteralPath $new -Force -ErrorAction Ignore
                if ([IO.File]::Exists($new)) { Start-Sleep -Milliseconds 100 }
            }
            # The earlier tty1, and what a run before this one left. One still running stays for
            # the next.
            Get-ChildItem -LiteralPath $bin -Force -ErrorAction Ignore |
                Where-Object Name -Match '^\.tty1-(new|old)\..+\.exe$' |
                Remove-Item -Force -ErrorAction Ignore
            Remove-Item -LiteralPath $tmp -Recurse -Force -ErrorAction Ignore
        }
        Write-Line "$said is installed, at $self.", ''

        $how = 'Start it with:'
        try {
            if (Add-Entry $bin) {
                Write-Line "tty1's folder was added to your PATH, so new terminals find tty1.", ''
            } else {
                Write-Line "tty1's folder is already on your PATH.", ''
            }
        } catch {
            Write-Line 'Your PATH could not be changed. Add this folder to it, then open a new terminal:', '', "    $bin", ''
            $how = 'In this terminal, start it with:'
        }
        if (-not (Test-Entry $env:Path $bin)) { $env:Path = "$bin;$env:Path" }

        $start = $self
        $first = Get-Command tty1 -CommandType Application -ErrorAction Ignore | Select-Object -First 1 -ExpandProperty Source
        if ($first -eq $self) {
            $start = 'tty1'
        } elseif ($first) {
            Write-Line "Another tty1 comes first on your PATH, at $first.", "Remove it, or put $bin before it. Until then, start"
            $how = 'this one with:'
        }
        $look = @{}
        if (-not $env:NO_COLOR) { $look.ForegroundColor = 'Green' }
        Write-Line $how, ''
        Write-Host "    $start" @look

        # The ISE is no terminal, and would wait for tty1 for good.
        if ([Console]::IsInputRedirected -or [Console]::IsOutputRedirected -or $Host.Name -like '*ISE Host') { return }
        Write-Line '', 'Opening the arcade.'
        & $self
    }

    # It never leaves by exit, which would close your window. A script that runs it reads
    # $LASTEXITCODE: 0 for installed, 1 for not.
    $protocol = [Net.ServicePointManager]::SecurityProtocol
    try {
        # GitHub asks for TLS 1.2, which an older PowerShell 5.1 has and does not offer.
        [Net.ServicePointManager]::SecurityProtocol = $protocol -bor [Net.SecurityProtocolType]::Tls12
        Install-Tty1
        $global:LASTEXITCODE = 0
    } catch {
        # What was thrown above is said as it is. Anything else is PowerShell's.
        if ($_.FullyQualifiedErrorId -ne $_.Exception.Message) { Write-Line 'Something stopped the installer. PowerShell said:' }
        Write-Line $_.Exception.Message
        $global:LASTEXITCODE = 1
    } finally {
        # Only if it was changed: where a company locks PowerShell down, that is what is refused.
        if ([Net.ServicePointManager]::SecurityProtocol -ne $protocol) { [Net.ServicePointManager]::SecurityProtocol = $protocol }
    }
}
