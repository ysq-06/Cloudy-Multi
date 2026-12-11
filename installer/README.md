# Cloudy Multi Windows installer

Run the commands from the repository root in Windows PowerShell 5.1 or PowerShell on Windows. They use Windows Installer COM, `makecab.exe`, and `msiexec.exe`, all included with Windows. No SDK, new tool download, or elevation is needed to build the MSI.

```powershell
# First produce a fresh Windows amd64 build of the app at the explicit path below.
# Use the packaging version assigned to the release; it need not match the app's internal version.
.\installer\Build-Installer.ps1 -AppExe .\installer\build\Cloudy-Multi.exe -Version 1.4.33 `
    -OutputPath .\installer\Cloudy-Multi-REQ033-Setup-x64.msi
.\installer\Test-Installer.ps1 -MsiPath .\installer\Cloudy-Multi-REQ033-Setup-x64.msi `
    -AppExe .\installer\build\Cloudy-Multi.exe -Version 1.4.33
```

The builder does not search for an executable or build one itself. Pass the exact newly built x64 executable. If you want to bundle documentation, pass the same explicit `-Documentation @('README.md','LICENSE')` argument to both scripts (ASCII file names for `.txt`, `.md`, `.pdf`, or `LICENSE`). No directory is swept into the package. Keep other files, including localized companion documentation, outside the package.

`Build-Installer.ps1` never overwrites an existing output. It stages only the named inputs, then embeds the CAB. On the same Windows tool version, identical inputs and MSI version produce byte-identical unsigned output. Package identity incorporates the payload hashes and an authoring revision; bump `package:v1` in both scripts when the MSI authoring changes. Product identity is stable for a given version; increment `-Version` when distributing a changed release. The result is unsigned; sign separately if your release process requires it.

The MSI installs for the current Windows user only: `%LOCALAPPDATA%\Cloudy-Multi\Cloudy-Multi.exe` and **Cloudy Multi** in Start. Uninstall **Cloudy Multi** from **Settings > Apps > Installed apps** (or Control Panel's **Programs and Features**). The MSI does not launch Cloudy, change account settings, or package user data. It does not remove unrelated files or application settings. A newer MSI replaces an older version from this installer family; standalone builds are not removed. Close Cloudy before upgrading or uninstalling.

`Test-Installer.ps1` audits MSI scope, tables, sequences, and shortcut target, then runs a silent administrative extraction (`msiexec /a`) in a disposable directory. It compares the extracted file list and SHA-256 hashes with the explicit inputs. It never performs a product install/uninstall or runs the payload. A true end-to-end install/upgrade/uninstall test would require a separate disposable Windows environment.
