; Cloudy Multi Inno Setup 打包脚本（简体中文）
; 说明：
;   1. 固定 AppId 后，新版安装包会自动识别上次 Inno Setup 安装路径。
;   2. 支持「覆盖安装 / 全新安装」可选：
;      - 检测到旧版时默认「覆盖安装」（保留 %LOCALAPPDATA%\Cloudy-Installed 全部配置、登录态与聚合歌单）；
;      - 首次安装时默认「全新安装」；若选择「全新安装」且存在旧版，会先静默卸载旧版并清理旧配置再安装。
;   3. 本脚本保持版本号为 1.20.3/261225。

#define MyAppName "Cloudy Multi"
#ifdef DisplayDiagnostic
#define MyAppVersion "1.20.2-rc.2 (Display Diagnostic)"
#else
#define MyAppVersion "1.20.3/261225"
#endif
#define MyAppPublisher "ysq-06"
#define MyAppExeName "Cloudy-Multi.exe"

[Setup]
; 固定 GUID，切勿改动，否则新版无法自动识别旧版安装目录
AppId={{B7F4E2A1-8C3D-4A9E-9F6B-5D2A1E8C4F30}
AppName={#MyAppName}
AppVersion={#MyAppVersion}
AppVerName={#MyAppName} {#MyAppVersion}
AppPublisher={#MyAppPublisher}
#ifdef DisplayDiagnostic
VersionInfoVersion=1.20.2.2
#else
VersionInfoVersion=1.20.3.2612
#endif
VersionInfoProductName={#MyAppName}
VersionInfoDescription={#MyAppName} Setup
#ifdef DisplayDiagnostic
; Same AppId and previous install directory. This build only upgrades in place.
DefaultDirName={localappdata}\Cloudy-Multi
#else
DefaultDirName={code:GetDefaultInstallDir}
#endif
UsePreviousAppDir=yes
UsePreviousTasks=yes
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
#ifdef DisplayDiagnostic
CloseApplications=yes
CloseApplicationsFilter=Cloudy-Multi.exe
#else
CloseApplications=no
#endif
RestartApplications=no
#ifdef DisplayDiagnostic
OutputDir=build\display
OutputBaseFilename=Cloudy-Multi-Setup-1.20.2-rc.2-Display
#else
OutputDir=build
OutputBaseFilename=Cloudy-Multi-Setup-1.20.3-261225
#endif
#ifdef DisplayDiagnostic
Compression=zip/6
CompressionThreads=1
#else
Compression=lzma2/ultra64
#endif
SolidCompression=yes
WizardStyle=modern
SetupIconFile=Cloudy-Multi.ico
UninstallDisplayIcon={app}\Cloudy-Multi.ico

[Languages]
Name: "chinesesimplified"; MessagesFile: "ChineseSimplified.isl"

[Tasks]
Name: "desktopicon"; Description: "创建桌面快捷方式"; GroupDescription: "附加任务:"; Flags: unchecked

[Files]
#ifdef DisplayDiagnostic
Source: "build\display\{#MyAppExeName}"; DestDir: "{app}"; Flags: ignoreversion
#else
Source: "build\{#MyAppExeName}"; DestDir: "{app}"; Flags: ignoreversion
#endif
Source: "..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "Cloudy-Multi.ico"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; IconFilename: "{app}\Cloudy-Multi.ico"
Name: "{autodesktop}\{#MyAppName}"; Filename: "{app}\{#MyAppExeName}"; IconFilename: "{app}\Cloudy-Multi.ico"; Tasks: desktopicon

[Run]
Filename: "{app}\{#MyAppExeName}"; Description: "启动 {#MyAppName}"; Flags: nowait postinstall skipifsilent

#ifndef DisplayDiagnostic
[Code]
var
  InstallModePage: TInputOptionWizardPage;
  HasOldVersion: Boolean;

function IsCloudyMultiDisplayName(const Name: String): Boolean;
var
  S: String;
begin
  S := Trim(Name);
  Result := (S = 'Cloudy Multi') or (Pos('Cloudy Multi ', S) = 1);
end;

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
    SubKey := 'Software\Microsoft\Windows\CurrentVersion\Uninstall\' + Names[I];
    if RegQueryStringValue(RootKey, SubKey, 'DisplayName', DisplayName) and
       IsCloudyMultiDisplayName(DisplayName) then
    begin
      if RegQueryStringValue(RootKey, SubKey, 'Inno Setup: App Path', InstLoc) then
      begin
        InstLoc := Trim(InstLoc);
        if (InstLoc <> '') and DirExists(InstLoc) then
        begin
          Result := InstLoc;
          Exit;
        end;
      end;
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

function HasCloudyMultiUninstallInRoot(const RootKey: Integer): Boolean;
var
  Names: TArrayOfString;
  I: Integer;
  SubKey, DisplayName: String;
begin
  Result := False;
  if not RegGetSubkeyNames(RootKey, 'Software\Microsoft\Windows\CurrentVersion\Uninstall', Names) then
    Exit;
  for I := 0 to GetArrayLength(Names) - 1 do
  begin
    SubKey := 'Software\Microsoft\Windows\CurrentVersion\Uninstall\' + Names[I];
    if RegQueryStringValue(RootKey, SubKey, 'DisplayName', DisplayName) and
       IsCloudyMultiDisplayName(DisplayName) then
    begin
      Result := True;
      Exit;
    end;
  end;
end;

function HasExistingCloudyMulti(): Boolean;
begin
  Result := RegKeyExists(HKCU, 'Software\Microsoft\Windows\CurrentVersion\Uninstall\{B7F4E2A1-8C3D-4A9E-9F6B-5D2A1E8C4F30}_is1') or
            RegKeyExists(HKLM, 'Software\Microsoft\Windows\CurrentVersion\Uninstall\{B7F4E2A1-8C3D-4A9E-9F6B-5D2A1E8C4F30}_is1') or
            HasCloudyMultiUninstallInRoot(HKCU) or
            HasCloudyMultiUninstallInRoot(HKLM) or
            FileExists(ExpandConstant('{localappdata}\Cloudy-Multi\Cloudy-Multi.exe')) or
            FileExists(ExpandConstant('{localappdata}\Cloudy-Multi\Cloudy-multi.exe'));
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
         IsCloudyMultiDisplayName(DisplayName) and
         RegQueryStringValue(RootKey, SubKey, 'UninstallString', UninstStr) and
         (Pos('MSIEXEC', Uppercase(UninstStr)) > 0) then
      begin
        Exec('msiexec.exe', '/x ' + Names[I] + ' /qn /norestart', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
      end;
    end;
  end;
end;

procedure CleanupOldInnoInRoot(const RootKey: Integer);
var
  SubKey, UninstStr, ExePath: String;
  ResultCode, QEnd: Integer;
begin
  SubKey := 'Software\Microsoft\Windows\CurrentVersion\Uninstall\{B7F4E2A1-8C3D-4A9E-9F6B-5D2A1E8C4F30}_is1';
  if not RegQueryStringValue(RootKey, SubKey, 'UninstallString', UninstStr) then
    Exit;
  UninstStr := Trim(UninstStr);
  if UninstStr = '' then
    Exit;
  if UninstStr[1] = '"' then
  begin
    Delete(UninstStr, 1, 1);
    QEnd := Pos('"', UninstStr);
    if QEnd > 0 then
      ExePath := Copy(UninstStr, 1, QEnd - 1)
    else
      ExePath := UninstStr;
  end
  else
  begin
    ExePath := UninstStr;
  end;
  if FileExists(ExePath) then
  begin
    Exec(ExePath, '/VERYSILENT /SUPPRESSMSGBOXES /NORESTART', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  end;
end;

procedure InitializeWizard;
var
  DescText: String;
begin
  HasOldVersion := HasExistingCloudyMulti();
  if HasOldVersion then
    DescText := '检测到当前电脑已安装 Cloudy Multi，默认选择「覆盖安装」以保留您的配置、登录态与聚合歌单。'
  else
    DescText := '未检测到旧版 Cloudy Multi，默认选择「全新安装」直接安装到本机。';

  InstallModePage := CreateInputOptionPage(
    wpWelcome,
    '选择安装方式',
    '请选择本次安装模式',
    DescText,
    True,
    False
  );
  InstallModePage.Add('覆盖安装（保留旧版配置、登录态与聚合歌单）');
  InstallModePage.Add('全新安装（若有旧版，先卸载旧版并清理旧配置后再安装；无旧版则直接安装）');

  if HasOldVersion then
    InstallModePage.SelectedValueIndex := 0
  else
    InstallModePage.SelectedValueIndex := 1;
end;

type
  TProcessEntry32W = record
    dwSize: Cardinal;
    cntUsage: Cardinal;
    th32ProcessID: Cardinal;
    th32DefaultHeapID: Cardinal;
    th32ModuleID: Cardinal;
    cntThreads: Cardinal;
    th32ParentProcessID: Cardinal;
    pcPriClassBase: Integer;
    dwFlags: Cardinal;
    szExeFile: array[0..259] of WideChar;
  end;

const
  TH32CS_SNAPPROCESS = $00000002;
  PROCESS_TERMINATE = $0001;
  SYNCHRONIZE = $00100000;
  INVALID_HANDLE_VALUE = -1;

function CreateToolhelp32Snapshot(dwFlags, th32ProcessID: Cardinal): THandle;
  external 'CreateToolhelp32Snapshot@kernel32.dll stdcall';
function Process32FirstW(hSnapshot: THandle; var lppe: TProcessEntry32W): BOOL;
  external 'Process32FirstW@kernel32.dll stdcall';
function Process32NextW(hSnapshot: THandle; var lppe: TProcessEntry32W): BOOL;
  external 'Process32NextW@kernel32.dll stdcall';
function OpenProcess(dwDesiredAccess: Cardinal; bInheritHandle: BOOL; dwProcessId: Cardinal): THandle;
  external 'OpenProcess@kernel32.dll stdcall';
function TerminateProcess(hProcess: THandle; uExitCode: Cardinal): BOOL;
  external 'TerminateProcess@kernel32.dll stdcall';
function WaitForSingleObject(hHandle: THandle; dwMilliseconds: Cardinal): Cardinal;
  external 'WaitForSingleObject@kernel32.dll stdcall';
function CloseHandle(hObject: THandle): BOOL;
  external 'CloseHandle@kernel32.dll stdcall';

function ExeNameFromEntry(const Entry: TProcessEntry32W): String;
var
  I: Integer;
begin
  Result := '';
  for I := 0 to 259 do
  begin
    if Entry.szExeFile[I] = #0 then
      Break;
    Result := Result + Entry.szExeFile[I];
  end;
end;

procedure StopRunningCloudyMulti();
var
  Snap, Proc: THandle;
  Entry: TProcessEntry32W;
  TargetLower: String;
  Stopped: Boolean;
begin
  // Enumerate and terminate directly via Win32 Toolhelp32 API:
  // no WMI deadlock (unlike taskkill /IM) and no hidden PowerShell alert in Huorong.
  TargetLower := 'cloudy-multi.exe';
  Stopped := False;
  Snap := CreateToolhelp32Snapshot(TH32CS_SNAPPROCESS, 0);
  if Snap = INVALID_HANDLE_VALUE then
    Exit;
  try
    Entry.dwSize := SizeOf(Entry);
    if Process32FirstW(Snap, Entry) then
    begin
      repeat
        if Lowercase(ExeNameFromEntry(Entry)) = TargetLower then
        begin
          Proc := OpenProcess(PROCESS_TERMINATE or SYNCHRONIZE, False, Entry.th32ProcessID);
          if Proc <> 0 then
          begin
            try
              TerminateProcess(Proc, 0);
              WaitForSingleObject(Proc, 3000);
              Stopped := True;
            finally
              CloseHandle(Proc);
            end;
          end;
        end;
      until not Process32NextW(Snap, Entry);
    end;
  finally
    CloseHandle(Snap);
  end;
  if Stopped then
    Sleep(200);
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  StopRunningCloudyMulti();
  Result := '';
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usUninstall then
    StopRunningCloudyMulti();
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssInstall then
  begin
    StopRunningCloudyMulti();
    if InstallModePage.SelectedValueIndex = 1 then
    begin
      if HasOldVersion then
      begin
        CleanupOldMsiInRoot(HKCU);
        CleanupOldMsiInRoot(HKLM);
        CleanupOldInnoInRoot(HKCU);
        CleanupOldInnoInRoot(HKLM);
        DelTree(ExpandConstant('{localappdata}\Cloudy-Installed'), True, True, True);
      end;
    end
    else
    begin
      CleanupOldMsiInRoot(HKCU);
      CleanupOldMsiInRoot(HKLM);
    end;
  end;
end;
#endif
