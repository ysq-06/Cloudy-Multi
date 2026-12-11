; Cloudy Multi Inno Setup 打包脚本
; 说明：
;   1. 固定 AppId 后，新版安装包会自动识别上次安装路径并覆盖升级。
;   2. 用户配置、网易云/QQ 登录态与「聚合收藏」歌单保存在 %LOCALAPPDATA%\Cloudy-Installed，
;      覆盖安装与卸载均不会删除用户数据（前提：打包使用带 distprofile.mode=installed 的 installer\build\Cloudy-Multi.exe）。
;   3. 编译方式：用 Inno Setup 6 打开本脚本或执行 ISCC.exe installer\Cloudy-Multi.iss。

#define MyAppName "Cloudy Multi"
#define MyAppVersion "1.01/261211"
#define MyAppPublisher "Cloudy"
#define MyAppExeName "Cloudy-Multi.exe"

[Setup]
; 固定 GUID，切勿改动，否则新版无法自动识别旧版安装目录
AppId={{B7F4E2A1-8C3D-4A9E-9F6B-5D2A1E8C4F30}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#MyAppVersion}
AppPublisher={#MyAppPublisher}
VersionInfoVersion=1.1.2612.11
VersionInfoProductName={#MyAppName}
VersionInfoDescription={#MyAppName} Setup
DefaultDirName={localappdata}\Cloudy-Multi
UsePreviousAppDir=yes
UsePreviousTasks=yes
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
CloseApplications=yes
CloseApplicationsFilter=Cloudy-Multi.exe,Cloudy-multi.exe
RestartApplications=no
OutputDir=build
OutputBaseFilename=Cloudy-Multi-Setup-1.01-261211
Compression=lzma2/ultra64
SolidCompression=yes
WizardStyle=modern
SetupIconFile=Cloudy-Multi.ico
UninstallDisplayIcon={app}\Cloudy-Multi.ico

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"
; 如本机 Inno Setup 安装了官方简体中文语言包，可取消下一行注释：
; Name: "chinesesimplified"; MessagesFile: "compiler:Languages\ChineseSimplified.isl"

[Tasks]
Name: "desktopicon"; Description: "创建桌面快捷方式"; GroupDescription: "附加任务:"; Flags: unchecked

[Files]
Source: "build\{#MyAppExeName}"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "Cloudy-Multi.ico"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; IconFilename: "{app}\Cloudy-Multi.ico"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; IconFilename: "{app}\Cloudy-Multi.ico"; Tasks: desktopicon

[Run]
Filename: "{app}\{#MyAppExeName}"; Description: "启动 {#MyAppName}"; Flags: nowait postinstall skipifsilent