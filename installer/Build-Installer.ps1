#Requires -Version 5.1
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$AppExe,
    [Parameter(Mandatory)][string]$Version,
    [Parameter(Mandatory)][string]$OutputPath,
    [string[]]$Documentation = @()
)
. (Join-Path $PSScriptRoot Installer.Common.ps1)

if ($Version -notmatch '^(0|[1-9][0-9]{0,2})\.(0|[1-9][0-9]{0,2})\.(0|[1-9][0-9]{0,4})$') {
    throw 'Version must be an MSI product version: major.minor.build, without leading zeroes.'
}
$major, $minor, $build = $Version.Split('.')
if ([int]$major -gt 255 -or [int]$minor -gt 255 -or [int]$build -gt 65535) { throw 'MSI version maximum is 255.255.65535.' }
$out = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputPath)
if ([IO.Path]::GetExtension($out) -ine '.msi') { throw 'OutputPath must end in .msi.' }
if (Test-Path -LiteralPath $out) { throw "Refusing to replace existing output: $out" }
$payload = @(Get-InstallerPayload $AppExe $Documentation)
$scratch = New-InstallerScratch
$installer = $db = $summary = $null

function Clear-StorageTimestamp([string]$Path) {
    # Windows structured storage writes wall-clock time to the CFB root directory entry.
    # MS-CFB §2.6.3 permits a zero FILETIME (no modified date). Clear only that field;
    # verify the signature, sector format and entry identity before touching the file.
    $stream = [IO.File]::Open($Path, [IO.FileMode]::Open, [IO.FileAccess]::ReadWrite)
    $reader = [IO.BinaryReader]::new($stream)
    try {
        $header = $reader.ReadBytes(512)
        if ($header.Length -ne 512 -or [BitConverter]::ToString($header, 0, 8) -cne 'D0-CF-11-E0-A1-B1-1A-E1' -or
            [BitConverter]::ToUInt16($header, 28) -ne 0xfffe) { throw 'Not a supported compound file.' }
        $shift = [BitConverter]::ToUInt16($header, 30)
        if ($shift -notin 9, 12) { throw 'Unexpected compound-file sector size.' }
        $offset = (1L + [BitConverter]::ToUInt32($header, 48)) * (1L -shl $shift)
        if ($offset -gt ($stream.Length - 128)) { throw 'Invalid compound-file root offset.' }
        $stream.Position = $offset
        $entry = $reader.ReadBytes(128)
        if ($entry[66] -ne 5 -or [BitConverter]::ToUInt16($entry, 64) -ne 22 -or
            [Text.Encoding]::Unicode.GetString($entry, 0, 20) -cne 'Root Entry') { throw 'Unexpected compound-file root entry.' }
        $stream.Position = $offset + 108
        $stream.Write([byte[]]::new(8), 0, 8)
    } finally { $reader.Dispose() }
}

try {
    # Stage only the named files. CAB members are the File-table IDs, not input paths.
    $ddf = @('.OPTION EXPLICIT', '.Set CabinetNameTemplate=payload.cab', '.Set DiskDirectory1=.',
        '.Set Cabinet=on', '.Set Compress=on', '.Set CompressionType=MSZIP', '.Set MaxDiskSize=0',
        '.Set MaxCabinetSize=0', '.Set RptFileName=payload.rpt', '.Set InfFileName=payload.inf')
    $hashes = for ($i = 0; $i -lt $payload.Count; $i++) {
        $file = $payload[$i]
        $staged = Join-Path $scratch $file.Id
        Copy-Item -LiteralPath $file.Item.FullName -Destination $staged
        $size = (Get-Item -LiteralPath $staged).Length
        if ($size -gt [int]::MaxValue) { throw "MSI FileSize limit exceeded: $($file.Name)" }
        $file | Add-Member NoteProperty Size ([int]$size)
        $file | Add-Member NoteProperty Sequence ($i + 1)
        [IO.File]::SetLastWriteTime($staged, [datetime]::new(2000, 1, 1))
        $ddf += $file.Id
        $hash = (Get-FileHash -LiteralPath $staged -Algorithm SHA256).Hash
        "$($file.Name):$hash"
    }
    [IO.File]::WriteAllLines((Join-Path $scratch 'payload.ddf'), $ddf, [Text.Encoding]::ASCII)
    Push-Location -LiteralPath $scratch
    try {
        $cabOutput = & "$env:SystemRoot\System32\makecab.exe" /F payload.ddf
        if ($LASTEXITCODE -ne 0) { throw "makecab failed ($LASTEXITCODE): $cabOutput" }
    } finally { Pop-Location }

    $msi = Join-Path $scratch 'Cloudy-Multi.msi'
    $installer = New-Object -ComObject WindowsInstaller.Installer
    $db = $installer.OpenDatabase($msi, 3) # msiOpenDatabaseModeCreate; mode is a COM VARIANT
    $schemas = @'
CREATE TABLE `Property` (`Property` CHAR(72) NOT NULL, `Value` CHAR(0) NOT NULL LOCALIZABLE PRIMARY KEY `Property`)
CREATE TABLE `Directory` (`Directory` CHAR(72) NOT NULL, `Directory_Parent` CHAR(72), `DefaultDir` CHAR(255) NOT NULL LOCALIZABLE PRIMARY KEY `Directory`)
CREATE TABLE `Feature` (`Feature` CHAR(38) NOT NULL, `Feature_Parent` CHAR(38), `Title` CHAR(64) LOCALIZABLE, `Description` CHAR(255) LOCALIZABLE, `Display` SHORT, `Level` SHORT NOT NULL, `Directory_` CHAR(72), `Attributes` SHORT NOT NULL PRIMARY KEY `Feature`)
CREATE TABLE `Component` (`Component` CHAR(72) NOT NULL, `ComponentId` CHAR(38), `Directory_` CHAR(72) NOT NULL, `Attributes` SHORT NOT NULL, `Condition` CHAR(255), `KeyPath` CHAR(72) PRIMARY KEY `Component`)
CREATE TABLE `FeatureComponents` (`Feature_` CHAR(38) NOT NULL, `Component_` CHAR(72) NOT NULL PRIMARY KEY `Feature_`, `Component_`)
CREATE TABLE `File` (`File` CHAR(72) NOT NULL, `Component_` CHAR(72) NOT NULL, `FileName` CHAR(255) NOT NULL LOCALIZABLE, `FileSize` LONG NOT NULL, `Version` CHAR(72), `Language` CHAR(20), `Attributes` SHORT, `Sequence` SHORT NOT NULL PRIMARY KEY `File`)
CREATE TABLE `Media` (`DiskId` SHORT NOT NULL, `LastSequence` SHORT NOT NULL, `DiskPrompt` CHAR(64) LOCALIZABLE, `Cabinet` CHAR(255), `VolumeLabel` CHAR(32), `Source` CHAR(72) PRIMARY KEY `DiskId`)
CREATE TABLE `Registry` (`Registry` CHAR(72) NOT NULL, `Root` SHORT NOT NULL, `Key` CHAR(255) NOT NULL LOCALIZABLE, `Name` CHAR(255) LOCALIZABLE, `Value` CHAR(0) LOCALIZABLE, `Component_` CHAR(72) NOT NULL PRIMARY KEY `Registry`)
CREATE TABLE `Shortcut` (`Shortcut` CHAR(72) NOT NULL, `Directory_` CHAR(72) NOT NULL, `Name` CHAR(128) NOT NULL LOCALIZABLE, `Component_` CHAR(72) NOT NULL, `Target` CHAR(72) NOT NULL, `Arguments` CHAR(255), `Description` CHAR(255) LOCALIZABLE, `Hotkey` SHORT, `Icon_` CHAR(72), `IconIndex` SHORT, `ShowCmd` SHORT, `WkDir` CHAR(72), `DisplayResourceDLL` CHAR(255), `DisplayResourceId` SHORT, `DescriptionResourceDLL` CHAR(255), `DescriptionResourceId` SHORT PRIMARY KEY `Shortcut`)
CREATE TABLE `RemoveFile` (`FileKey` CHAR(72) NOT NULL, `Component_` CHAR(72) NOT NULL, `FileName` CHAR(255) LOCALIZABLE, `DirProperty` CHAR(72) NOT NULL, `InstallMode` SHORT NOT NULL PRIMARY KEY `FileKey`)
CREATE TABLE `Upgrade` (`UpgradeCode` CHAR(38) NOT NULL, `VersionMin` CHAR(20), `VersionMax` CHAR(20), `Language` CHAR(255), `Attributes` LONG NOT NULL, `Remove` CHAR(255), `ActionProperty` CHAR(72) NOT NULL PRIMARY KEY `UpgradeCode`, `VersionMin`, `VersionMax`, `Language`, `Attributes`)
CREATE TABLE `LaunchCondition` (`Condition` CHAR(255) NOT NULL, `Description` CHAR(255) NOT NULL LOCALIZABLE PRIMARY KEY `Condition`)
CREATE TABLE `InstallExecuteSequence` (`Action` CHAR(72) NOT NULL, `Condition` CHAR(255), `Sequence` SHORT PRIMARY KEY `Action`)
CREATE TABLE `AdminExecuteSequence` (`Action` CHAR(72) NOT NULL, `Condition` CHAR(255), `Sequence` SHORT PRIMARY KEY `Action`)
'@
    foreach ($sql in ($schemas -split '\r?\n')) { Set-MsiRow $db $installer $sql }
    $properties = [ordered]@{
        ProductName = 'Cloudy Multi'; Manufacturer = 'Cloudy'; ProductLanguage = '1033'
        ProductCode = (Get-InstallerGuid "product:$Version"); UpgradeCode = $InstallerUpgradeCode
        ProductVersion = $Version; INSTALLLEVEL = '1'; ARPNOMODIFY = '1'; ARPNOREPAIR = '1'
        SecureCustomProperties = 'CLOUDY_OLDER;CLOUDY_NEWER'
    }
    # ALLUSERS is intentionally absent; with summary bit 3 set this is a limited per-user package.
    foreach ($entry in $properties.GetEnumerator()) {
        Set-MsiRow $db $installer 'INSERT INTO `Property` (`Property`,`Value`) VALUES (?,?)' @($entry.Key, $entry.Value)
    }
    foreach ($row in @(@('TARGETDIR', $null, 'SourceDir'), @('LocalAppDataFolder','TARGETDIR','.'),
        @('INSTALLDIR','LocalAppDataFolder','CLOUDY~1|Cloudy-Multi'), @('ProgramMenuFolder','TARGETDIR','.'))) {
        Set-MsiRow $db $installer 'INSERT INTO `Directory` (`Directory`,`Directory_Parent`,`DefaultDir`) VALUES (?,?,?)' $row
    }
    Set-MsiRow $db $installer 'INSERT INTO `Feature` (`Feature`,`Title`,`Display`,`Level`,`Attributes`) VALUES (?,?,?,?,?)' @('Cloudy','Cloudy Multi',1,1,8)

    function Add-UserComponent([string]$Id, [string]$Directory, [string]$KeyName) {
        $keyPath = "R$Id"
        Set-MsiRow $db $installer 'INSERT INTO `Component` (`Component`,`ComponentId`,`Directory_`,`Attributes`,`KeyPath`) VALUES (?,?,?,?,?)' @($Id, (Get-InstallerGuid "component:$KeyName"), $Directory, 260, $keyPath)
        Set-MsiRow $db $installer 'INSERT INTO `FeatureComponents` (`Feature_`,`Component_`) VALUES (?,?)' @('Cloudy', $Id)
        Set-MsiRow $db $installer 'INSERT INTO `Registry` (`Registry`,`Root`,`Key`,`Name`,`Value`,`Component_`) VALUES (?,?,?,?,?,?)' @($keyPath, 1, $InstallerRegistryKey, $KeyName, '#1', $Id)
    }
    $docIndex = 0
    foreach ($file in $payload) {
        Add-UserComponent $file.Component 'INSTALLDIR' $file.Name.ToLowerInvariant()
        $name = if ($file.Id -eq 'AppFile') { "CLOUDY~1.EXE|$($file.Name)" }
        else { $docIndex++; ('D{0:D7}.DOC|{1}' -f $docIndex, $file.Name) }
        Set-MsiRow $db $installer 'INSERT INTO `File` (`File`,`Component_`,`FileName`,`FileSize`,`Attributes`,`Sequence`) VALUES (?,?,?,?,?,?)' @($file.Id, $file.Component, $name, $file.Size, 16384, $file.Sequence)
    }
    Add-UserComponent 'MenuComponent' 'ProgramMenuFolder' 'StartMenuShortcut'
    Set-MsiRow $db $installer 'INSERT INTO `Shortcut` (`Shortcut`,`Directory_`,`Name`,`Component_`,`Target`,`Description`,`WkDir`) VALUES (?,?,?,?,?,?,?)' @('CloudyMenu','ProgramMenuFolder','CLOUDY~1|Cloudy Multi','MenuComponent','[#AppFile]','Cloudy Multi','INSTALLDIR')
    Set-MsiRow $db $installer 'INSERT INTO `RemoveFile` (`FileKey`,`Component_`,`DirProperty`,`InstallMode`) VALUES (?,?,?,?)' @('RemoveInstallDir','AppComponent','INSTALLDIR',2)
    Set-MsiRow $db $installer 'INSERT INTO `Media` (`DiskId`,`LastSequence`,`Cabinet`) VALUES (?,?,?)' @(1,$payload.Count,'#payload.cab')
    Set-MsiRow $db $installer 'INSERT INTO `_Streams` (`Name`,`Data`) VALUES (?,?)' @('payload.cab',(Join-Path $scratch 'payload.cab')) 2

    # Older versions are removed within this transaction; newer ones block downgrade.
    Set-MsiRow $db $installer 'INSERT INTO `Upgrade` (`UpgradeCode`,`VersionMax`,`Attributes`,`ActionProperty`) VALUES (?,?,?,?)' @($InstallerUpgradeCode,$Version,0,'CLOUDY_OLDER')
    Set-MsiRow $db $installer 'INSERT INTO `Upgrade` (`UpgradeCode`,`VersionMin`,`Attributes`,`ActionProperty`) VALUES (?,?,?,?)' @($InstallerUpgradeCode,$Version,2,'CLOUDY_NEWER')
    Set-MsiRow $db $installer 'INSERT INTO `LaunchCondition` (`Condition`,`Description`) VALUES (?,?)' @('NOT CLOUDY_NEWER OR Installed','A newer version of Cloudy Multi is already installed.')
    Set-MsiRow $db $installer 'INSERT INTO `LaunchCondition` (`Condition`,`Description`) VALUES (?,?)' @('NOT ALLUSERS','Cloudy Multi can only be installed for the current user.')

    foreach ($table in @('InstallExecuteSequence','AdminExecuteSequence')) {
        $actions = if ($table -eq 'InstallExecuteSequence') { $InstallerExecuteActions } else { $InstallerAdminActions }
        $sql = 'INSERT INTO `{0}` (`Action`,`Sequence`) VALUES (?,?)' -f $table
        foreach ($action in $actions.GetEnumerator()) { Set-MsiRow $db $installer $sql @($action.Key, $action.Value) }
    }

    $summary = $db.SummaryInformation(20)
    foreach ($pair in @(@(1,1252), @(2,'Installation Database'), @(3,'Cloudy Multi'), @(4,'Cloudy'),
        @(7,'x64;1033'), @(9,(Get-InstallerGuid ('package:v1:' + $Version + ':' + ($hashes -join ';')))),
        @(14,500), @(15,10), @(18,'Cloudy Multi native Windows Installer builder'), @(19,2))) {
        $summary.Property($pair[0]) = $pair[1]
    }
    $summary.Persist()
    $db.Commit()
    Close-Msi $summary; $summary = $null
    Close-Msi $db; $db = $null
    Clear-StorageTimestamp $msi
    [void][IO.Directory]::CreateDirectory([IO.Path]::GetDirectoryName($out))
    [IO.File]::Copy($msi, $out, $false)
    Get-Item -LiteralPath $out
} finally {
    Close-Msi $summary
    Close-Msi $db
    Close-Msi $installer
    Remove-Item -LiteralPath $scratch -Recurse -Force
}
