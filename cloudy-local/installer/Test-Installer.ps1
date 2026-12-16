#Requires -Version 5.1
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$MsiPath,
    [Parameter(Mandatory)][string]$AppExe,
    [string]$Version,
    [string[]]$Documentation = @()
)
. (Join-Path $PSScriptRoot Installer.Common.ps1)

function Assert-Package([bool]$Condition, [string]$Message) {
    if (-not $Condition) { throw "MSI verification failed: $Message" }
}

function Assert-Rows($Database, [string]$Sql, [object[]]$Expected) {
    $actual = @(Get-MsiRows $Database $Sql | ForEach-Object { $_ -join '|' })
    $want = @($Expected | ForEach-Object { $_ -join '|' })
    $diff = @(Compare-Object -ReferenceObject ($want | Sort-Object) -DifferenceObject ($actual | Sort-Object) -CaseSensitive)
    Assert-Package ($actual.Count -eq $want.Count -and $diff.Count -eq 0) "$Sql ; expected [$($want -join '; ')]; got [$($actual -join '; ')]"
}

$msi = Get-Item -LiteralPath $MsiPath
Assert-Package ($msi -is [IO.FileInfo] -and $msi.Extension -ieq '.msi') 'MsiPath must be an existing .msi file.'
$payload = @(Get-InstallerPayload $AppExe $Documentation)
$installer = $db = $summary = $null
function Test-MsiDatabase([string]$LocalMsi) {
  try {
    $installer = New-Object -ComObject WindowsInstaller.Installer
    $db = $installer.OpenDatabase($LocalMsi, 0)
    $summary = $db.SummaryInformation(0)
    Assert-Package ($summary.Property(7) -ceq 'x64;1033') 'Incorrect architecture/language.'
    Assert-Package ($summary.Property(14) -eq 500 -and $summary.Property(15) -eq 10) 'Expected MSI 5.0, embedded compressed files and no elevation.'

    # Check exact table allowlist and the standard administrative sequence before using /a.
    Assert-Rows $db 'SELECT `Name` FROM `_Tables`' @('Property','Directory','Feature','Component','FeatureComponents','File','Media','Registry','Shortcut','RemoveFile','Upgrade','LaunchCondition','InstallExecuteSequence','AdminExecuteSequence')
    Assert-Rows $db 'SELECT `Directory`,`Directory_Parent`,`DefaultDir` FROM `Directory`' @(
        @('TARGETDIR','','SourceDir'), @('LocalAppDataFolder','TARGETDIR','.'),
        @('INSTALLDIR','LocalAppDataFolder','CLOUDY~1|Cloudy-Multi'), @('ProgramMenuFolder','TARGETDIR','.'))
    Assert-Rows $db 'SELECT `Shortcut`,`Directory_`,`Name`,`Component_`,`Target`,`Arguments`,`WkDir` FROM `Shortcut`' @(
        ,@('CloudyMenu','ProgramMenuFolder','CLOUDY~1|Cloudy Multi','MenuComponent','[#AppFile]','','INSTALLDIR'))
    Assert-Rows $db 'SELECT `DiskId`,`LastSequence`,`Cabinet`,`Source` FROM `Media`' @(
        ,@(1,$payload.Count,'#payload.cab',''))
    Assert-Rows $db 'SELECT `Name` FROM `_Streams`' @('payload.cab',([char]5 + 'SummaryInformation'))
    Assert-Rows $db 'SELECT `FileKey`,`Component_`,`FileName`,`DirProperty`,`InstallMode` FROM `RemoveFile`' @(
        ,@('RemoveInstallDir','AppComponent','','INSTALLDIR',2))

    $props = @{}
    Get-MsiRows $db 'SELECT `Property`,`Value` FROM `Property`' | ForEach-Object { $props[$_[0]] = $_[1] }
    Assert-Package ($props['ProductVersion'] -match '^\d{1,3}\.\d{1,3}\.\d{1,5}$') 'Missing MSI ProductVersion.'
    if ($Version) { Assert-Package ($props['ProductVersion'] -ceq $Version) 'ProductVersion differs from the requested version.' }
    $productVersion = $props['ProductVersion']
    Assert-Rows $db 'SELECT `Property`,`Value` FROM `Property`' @(
        @('ProductName','Cloudy Multi'), @('Manufacturer','Cloudy'), @('ProductLanguage','1033'),
        @('ProductCode',(Get-InstallerGuid "product:$productVersion")), @('UpgradeCode',$InstallerUpgradeCode),
        @('ProductVersion',$productVersion), @('INSTALLLEVEL','1'), @('ARPNOMODIFY','1'), @('ARPNOREPAIR','1'),
        @('SecureCustomProperties','CLOUDY_OLDER;CLOUDY_NEWER'))
    Assert-Rows $db 'SELECT `UpgradeCode`,`VersionMin`,`VersionMax`,`Attributes`,`ActionProperty` FROM `Upgrade`' @(
        @($InstallerUpgradeCode,'',$productVersion,0,'CLOUDY_OLDER'), @($InstallerUpgradeCode,$productVersion,'',2,'CLOUDY_NEWER'))
    Assert-Rows $db 'SELECT `Condition` FROM `LaunchCondition`' @('NOT ALLUSERS','NOT CLOUDY_NEWER OR Installed')
    Assert-Rows $db 'SELECT `Feature`,`Level`,`Attributes` FROM `Feature`' @(,@('Cloudy',1,8))

    $fileRows = @()
    $componentRows = @()
    $registryRows = @()
    $featureComponentRows = @()
    $hashes = @()
    for ($i = 0; $i -lt $payload.Count; $i++) {
        $file = $payload[$i]
        $name = if ($file.Id -eq 'AppFile') { "CLOUDY~1.EXE|$($file.Name)" } else { ('D{0:D7}.DOC|{1}' -f $i, $file.Name) }
        $key = $file.Name.ToLowerInvariant()
        $fileRows += ,@($file.Id,$file.Component,$name,$file.Item.Length,16384,($i + 1))
        $componentRows += ,@($file.Component,(Get-InstallerGuid "component:$key"),'INSTALLDIR',260,"R$($file.Component)")
        $registryRows += ,@("R$($file.Component)",1,$InstallerRegistryKey,$key,'#1',$file.Component)
        $featureComponentRows += ,@('Cloudy',$file.Component)
        $hashes += "$($file.Name):$((Get-FileHash -LiteralPath $file.Item.FullName -Algorithm SHA256).Hash)"
    }
    $componentRows += ,@('MenuComponent',(Get-InstallerGuid 'component:StartMenuShortcut'),'ProgramMenuFolder',260,'RMenuComponent')
    $registryRows += ,@('RMenuComponent',1,$InstallerRegistryKey,'StartMenuShortcut','#1','MenuComponent')
    $featureComponentRows += ,@('Cloudy','MenuComponent')
    Assert-Package ($summary.Property(9) -ceq (Get-InstallerGuid ('package:v1:' + $productVersion + ':' + ($hashes -join ';')))) 'PackageCode does not match the supplied payload.'
    Assert-Rows $db 'SELECT `File`,`Component_`,`FileName`,`FileSize`,`Attributes`,`Sequence` FROM `File`' $fileRows
    Assert-Rows $db 'SELECT `Component`,`ComponentId`,`Directory_`,`Attributes`,`KeyPath` FROM `Component`' $componentRows
    Assert-Rows $db 'SELECT `Registry`,`Root`,`Key`,`Name`,`Value`,`Component_` FROM `Registry`' $registryRows
    Assert-Rows $db 'SELECT `Feature_`,`Component_` FROM `FeatureComponents`' $featureComponentRows
    foreach ($table in @('InstallExecuteSequence','AdminExecuteSequence')) {
        $actions = if ($table -eq 'InstallExecuteSequence') { $InstallerExecuteActions } else { $InstallerAdminActions }
        $expected = foreach ($action in $actions.GetEnumerator()) { ,@($action.Key,'',$action.Value) }
        Assert-Rows $db ('SELECT `Action`,`Condition`,`Sequence` FROM `{0}`' -f $table) $expected
    }
    $productVersion
  } finally {
    Close-Msi $summary
    Close-Msi $db
    Close-Msi $installer
  }
}

$scratch = New-InstallerScratch
try {
    # /a lays out an administrative source image, not a product install. The validated
    # AdminExecuteSequence has no registration, registry, shortcut or launch actions.
    $localMsi = Join-Path $scratch 'source.msi'
    Copy-Item -LiteralPath $msi.FullName -Destination $localMsi
    $productVersion = Test-MsiDatabase $localMsi
    $target = Join-Path $scratch 'image'
    $installDir = Join-Path $target 'Cloudy-Multi'
    $log = Join-Path $scratch 'extract.log'
    $argsLine = "/a `"$localMsi`" TARGETDIR=`"$target`" INSTALLDIR=`"$installDir`" /qn /norestart /l*v `"$log`""
    $proc = Start-Process -FilePath "$env:SystemRoot\System32\msiexec.exe" -ArgumentList $argsLine -Wait -PassThru
    if ($proc.ExitCode -ne 0) {
        $logExcerpt = if (Test-Path -LiteralPath $log) { (Get-Content -LiteralPath $log -Tail 80) -join "`n" }
        throw "Administrative extraction failed ($($proc.ExitCode)).`n$logExcerpt"
    }
    $actualPaths = @(Get-ChildItem -LiteralPath $target -File -Recurse -Force | ForEach-Object { $_.FullName })
    $expectedPaths = @((Join-Path $target 'source.msi')) + @($payload | ForEach-Object { Join-Path $installDir $_.Name })
    Assert-Package ($actualPaths.Count -eq $expectedPaths.Count -and -not (Compare-Object $expectedPaths $actualPaths -CaseSensitive)) 'Extracted files differ from the requested payload.'
    foreach ($file in $payload) {
        $actualHash = (Get-FileHash -LiteralPath (Join-Path $installDir $file.Name) -Algorithm SHA256).Hash
        $expectedHash = (Get-FileHash -LiteralPath $file.Item.FullName -Algorithm SHA256).Hash
        Assert-Package ($actualHash -ceq $expectedHash) "Extracted SHA256 mismatch for $($file.Name)."
        Write-Output "$($file.Name) SHA256=$actualHash"
    }
    Write-Output "PASS: MSI $productVersion structure, per-user registration, Start Menu target and isolated administrative extraction."
} finally {
    Remove-Item -LiteralPath $scratch -Recurse -Force
}
