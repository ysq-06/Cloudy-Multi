Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Close-Msi($Object) {
    if ($null -ne $Object) { [void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($Object) }
}

function Set-MsiRow($Database, $Installer, [string]$Sql, [object[]]$Values = @(), [int]$StreamField = 0) {
    $view = $record = $null
    try {
        $view = $Database.OpenView($Sql)
        if ($Values.Count) {
            $record = $Installer.CreateRecord($Values.Count)
            for ($i = 0; $i -lt $Values.Count; $i++) {
                $value = $Values[$i]
                if ($null -eq $value) { continue }
                if (($i + 1) -eq $StreamField) { [void]$record.SetStream(($i + 1), $value) }
                elseif ($value -is [int]) { $record.IntegerData($i + 1) = $value }
                else { $record.StringData($i + 1) = [string]$value }
            }
        }
        [void]$view.Execute($record)
    } catch { throw "$Sql : $($_.Exception.Message)" }
    finally {
        Close-Msi $record
        Close-Msi $view
    }
}

function Get-MsiRows($Database, [string]$Sql) {
    $view = $record = $null
    try {
        $view = $Database.OpenView($Sql)
        [void]$view.Execute($null)
        while ($null -ne ($record = $view.Fetch())) {
            try {
                $count = $record.GetType().InvokeMember('FieldCount', 'GetProperty', $null, $record, @())
                $values = for ($i = 1; $i -le $count; $i++) { $record.StringData($i) }
                ,@($values)
            } finally { Close-Msi $record; $record = $null }
        }
    } finally { Close-Msi $view }
}

function New-InstallerScratch {
    $path = Join-Path ([IO.Path]::GetTempPath()) ('cloudy-msi-' + [Guid]::NewGuid().ToString('N'))
    (New-Item -ItemType Directory -Path $path).FullName
}

function Get-InstallerPayload([string]$AppExe, [string[]]$Documentation = @()) {
    $app = Get-Item -LiteralPath $AppExe
    if ($app -isnot [IO.FileInfo] -or $app.Extension -ine '.exe') { throw 'AppExe must be an explicit .exe file.' }
    $reader = [IO.BinaryReader]::new([IO.File]::OpenRead($app.FullName))
    try {
        # IMAGE_FILE_MACHINE_AMD64; check the PE and optional header as well as the CPU field.
        if ($reader.BaseStream.Length -lt 64 -or $reader.ReadUInt16() -ne 0x5a4d) { throw 'AppExe is not a PE executable.' }
        $reader.BaseStream.Position = 60
        $pe = $reader.ReadInt32()
        if ($pe -lt 64 -or $pe -gt ($reader.BaseStream.Length - 26)) { throw 'AppExe has an invalid PE header.' }
        $reader.BaseStream.Position = $pe
        if ($reader.ReadUInt32() -ne 0x4550 -or $reader.ReadUInt16() -ne 0x8664) { throw 'AppExe must be built for Windows x64 (GOARCH=amd64).' }
        $reader.BaseStream.Position = $pe + 22
        $characteristics = $reader.ReadUInt16()
        if (-not ($characteristics -band 2) -or ($characteristics -band 0x2000) -or $reader.ReadUInt16() -ne 0x20b) { throw 'AppExe must be a Windows x64 PE32+ executable, not a DLL.' }
    } finally { $reader.Dispose() }

    [pscustomobject]@{ Id = 'AppFile'; Component = 'AppComponent'; Name = 'Cloudy-Multi.exe'; Item = $app }
    $docs = @{}
    foreach ($path in $Documentation) {
        $doc = Get-Item -LiteralPath $path
        # Keep table/CAB names portable and do not accept more executables or config/secrets.
        if ($doc -isnot [IO.FileInfo] -or $doc.Name -notmatch '^(?:LICENSE|[A-Za-z0-9][A-Za-z0-9._-]{0,58}\.(?:txt|md|pdf))$' -or
            $doc.BaseName -match '^(?:CON|PRN|AUX|NUL|COM[1-9]|LPT[1-9])(?:\.|$)') { throw "Not a supported documentation filename: $path" }
        $name = $doc.Name.ToLowerInvariant()
        if ($docs.ContainsKey($name)) { throw "Duplicate documentation filename: $name" }
        $docs[$name] = $doc
    }
    foreach ($name in ($docs.Keys | Sort-Object -CaseSensitive)) {
        $id = (Get-InstallerGuid "documentation:$name").Replace('-', '').Trim('{}')
        [pscustomobject]@{ Id = "F$id"; Component = "C$id"; Name = $docs[$name].Name; Item = $docs[$name] }
    }
}

# SHA-256 name-based UUID (version 8), with a package-specific namespace.
function Get-InstallerGuid([string]$Name) {
    $sha = [Security.Cryptography.SHA256]::Create()
    try { $bytes = $sha.ComputeHash([Text.Encoding]::UTF8.GetBytes("Cloudy-Multi/windows-msi/$Name")) }
    finally { $sha.Dispose() }
    $bytes[6] = ($bytes[6] -band 15) -bor 128
    $bytes[8] = ($bytes[8] -band 63) -bor 128
    $hex = [BitConverter]::ToString($bytes, 0, 16).Replace('-', '')
    '{' + $hex.Insert(20, '-').Insert(16, '-').Insert(12, '-').Insert(8, '-') + '}'
}

$InstallerUpgradeCode = Get-InstallerGuid 'upgrade'
$InstallerRegistryKey = 'Software\Cloudy-Multi\Installer'

# No custom actions and no installer UI code. These are all standard MSI actions.
$InstallerExecuteActions = [ordered]@{
    FindRelatedProducts = 25; LaunchConditions = 100; CostInitialize = 800; FileCost = 900
    CostFinalize = 1000; InstallValidate = 1400; InstallInitialize = 1500; RemoveExistingProducts = 1525
    ProcessComponents = 1600; UnpublishFeatures = 1800; RemoveRegistryValues = 2600
    RemoveShortcuts = 3200; RemoveFiles = 3500; RemoveFolders = 3600; InstallFiles = 4000
    CreateShortcuts = 4500; WriteRegistryValues = 5000; RegisterUser = 6000
    RegisterProduct = 6100; PublishFeatures = 6300; PublishProduct = 6400; InstallFinalize = 6600
}
$InstallerAdminActions = [ordered]@{
    CostInitialize = 800; FileCost = 900; CostFinalize = 1000; InstallValidate = 1400
    InstallInitialize = 1500; InstallAdminPackage = 3900; InstallFiles = 4000; InstallFinalize = 6600
}
