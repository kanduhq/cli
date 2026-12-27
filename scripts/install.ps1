# Runs through Invoke-Expression, in the caller's session: `exit` would close their window, and settings made outside this block would stay behind.
& {
    $ErrorActionPreference = 'Stop'
    $ProgressPreference = 'SilentlyContinue'
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

    $repo = 'kanduhq/cli'

    $processor = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
    $arch = switch ($processor) {
        'AMD64' { 'amd64' }
        'ARM64' { 'arm64' }
        default { throw "kandu: unsupported processor $processor" }
    }

    $base = if ($env:KANDU_VERSION -and $env:KANDU_VERSION -ne 'latest') {
        "https://github.com/$repo/releases/download/$env:KANDU_VERSION"
    } else {
        "https://github.com/$repo/releases/latest/download"
    }
    $archive = "kandu_windows_$arch.zip"
    $dir = if ($env:KANDU_INSTALL_DIR) { $env:KANDU_INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA 'Programs\kandu' }

    $tmp = Join-Path ([IO.Path]::GetTempPath()) ([Guid]::NewGuid())
    New-Item -ItemType Directory -Path $tmp | Out-Null

    try {
        $zip = Join-Path $tmp $archive
        $checksums = Join-Path $tmp 'checksums.txt'
        Invoke-WebRequest "$base/$archive" -OutFile $zip -UseBasicParsing
        Invoke-WebRequest "$base/checksums.txt" -OutFile $checksums -UseBasicParsing

        $expected = Get-Content $checksums | Where-Object { $_.EndsWith(" $archive") } | ForEach-Object { $_.Split(' ')[0] }
        # .NET rather than Get-FileHash and Expand-Archive: Windows' default execution policy can block the script modules those come from.
        $sha256 = [Security.Cryptography.SHA256]::Create()
        $actual = [BitConverter]::ToString($sha256.ComputeHash([IO.File]::ReadAllBytes($zip))).Replace('-', '')
        if (-not $expected -or $expected -ne $actual) {
            throw "kandu: checksum mismatch for $archive; not installing"
        }

        Add-Type -AssemblyName System.IO.Compression.FileSystem
        [IO.Compression.ZipFile]::ExtractToDirectory($zip, (Join-Path $tmp 'kandu'))

        New-Item -ItemType Directory -Force -Path $dir | Out-Null
        $exe = Join-Path $dir 'kandu.exe'
        Copy-Item (Join-Path $tmp 'kandu\kandu.exe') $exe -Force
    } finally {
        Remove-Item $tmp -Recurse -Force
    }

    # Through the registry because [Environment] expands entries such as %USERPROFILE%, and would save them expanded.
    $key = [Microsoft.Win32.Registry]::CurrentUser.OpenSubKey('Environment', $true)
    $path = $key.GetValue('Path', '', 'DoNotExpandEnvironmentNames')
    if ($path.Split(';') -notcontains $dir) {
        $key.SetValue('Path', (@($path.Split(';') | Where-Object { $_ }) + $dir) -join ';', 'ExpandString')
        # Registry writes are silent; this one tells open programs that PATH changed.
        [Environment]::SetEnvironmentVariable('KANDU_PATH_CHANGED', $null, 'User')
    }
    $key.Close()
    if ($env:Path.Split(';') -notcontains $dir) {
        $env:Path = "$env:Path;$dir"
    }

    Write-Host "Installed $(& $exe --version) to $exe"
    Write-Host 'Next: kandu auth login'
}
