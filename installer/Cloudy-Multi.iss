; Cloudy Multi Inno Setup 打包脚本
; 说明：
;   1. 固定 AppId 后，新版安装包会自动识别上次 Inno Setup 安装路径并覆盖升级。
;   2. 同时兼容从早期 MSI 版（v1.4.35 等）平滑升级：自动探测旧安装位置并在安装前静默卸载旧 MSI 登记，
;      避免「已安装的应用」里重复出现两条 Cloudy Multi。
;   3. 用户配置、网易云/QQ 登录态与「聚合收藏」歌单保存在 %LOCALAPPDATA%\Cloudy-Installed，
;      覆盖安装、卸载旧 MSI 或卸载新版均不会删除用户数据。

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
DefaultDirName={code:GetDefaultInstallDir}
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

[Code]
function FindExistingInstallDirInRoot(const RootKey: Integer): String;
var
  Names: TArrayOfString;
  I: Integer;
  SubKey, DisplayName, InstLoc, DispIcon: String;
begin
  Result := '';
  if not RegGetSubkeyNames(RootKey, 'Software\Microsoft\Windows\CurrentVersion\Uninstall', Names) then
    Exit;
  for I := 0 to GetArrayLength(Names) - 1 do
  begin
    if Pos('B7F4E2A1-8C3D-4A9E-9F6B-5D2A1E8C4F30', Uppercase(Names[I])) > 0 then
      Continue;
    SubKey := 'Software\Microsoft\Windows\CurrentVersion\Uninstall\' + Names[I];
    if RegQueryStringValue(RootKey, SubKey, 'DisplayName', DisplayName) and
       (Trim(DisplayName) = 'Cloudy Multi') then
    begin
      if RegQueryStringValue(RootKey, SubKey, 'InstallLocation', InstLoc) then
      begin
        InstLoc := Trim(InstLoc);
        if (InstLoc <> '') and DirExists(InstLoc) then
        begin
          Result := InstLoc;
          Exit;
        end;
      end;
      if RegQueryStringValue(RootKey, SubKey, 'DisplayIcon', DispIcon) then
      begin
        DispIcon := RemoveQuotes(Trim(DispIcon));
        if Pos(',', DispIcon) > 0 then
          DispIcon := Copy(DispIcon, 1, Pos(',', DispIcon) - 1);
        if (DispIcon <> '') and FileExists(DispIcon) then
        begin
          Result := ExtractFileDir(DispIcon);
          Exit;
        end;
      end;
    end;
  end;
end;

function GetDefaultInstallDir(Param: String): String;
begin
  Result := FindExistingInstallDirInRoot(HKCU);
  if Result <> '' then
    Exit;
  Result := FindExistingInstallDirInRoot(HKLM);
  if Result <> '' then
    Exit;
  Result := ExpandConstant('{localappdata}\Cloudy-Multi');
end;

procedure CleanupOldMsiInRoot(const RootKey: Integer);
var
  Names: TArrayOfString;
  I, ResultCode: Integer;
  SubKey, DisplayName, UninstStr: String;
begin
  if not RegGetSubkeyNames(RootKey, 'Software\Microsoft\Windows\CurrentVersion\Uninstall', Names) then
    Exit;
  for I := 0 to GetArrayLength(Names) - 1 do
  begin
    if (Length(Names[I]) = 38) and (Names[I][1] = '{') and (Names[I][38] = '}') then
    begin
      SubKey := 'Software\Microsoft\Windows\CurrentVersion\Uninstall\' + Names[I];
      if RegQueryStringValue(RootKey, SubKey, 'DisplayName', DisplayName) and
         (Trim(DisplayName) = 'Cloudy Multi') and
         RegQueryStringValue(RootKey, SubKey, 'UninstallString', UninstStr) and
         (Pos('MSIEXEC', Uppercase(UninstStr)) > 0) then
      begin
        Exec('msiexec.exe', '/x ' + Names[I] + ' /qn /norestart', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
      end;
    end;
  end;
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssInstall then
  begin
    CleanupOldMsiInRoot(HKCU);
    CleanupOldMsiInRoot(HKLM);
  end;
end;