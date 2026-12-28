#define Source "..\dist\kaliumdrive-windows-amd64"
[Setup]
AppId=dev.kaliumsoft.kaliumdrive
AppName=KaliumDrive
AppVersion={#GetEnv("DRIVE_VERSION")}
AppPublisher=Kalium Software
AppPublisherURL=https://kaliumsoft.dev/kaliumdrive/
DefaultDirName={autopf}\KaliumDrive
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog commandline
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
UninstallDisplayIcon={app}\kaliumdrive.exe
OutputDir=..\dist
OutputBaseFilename=kaliumdrive-windows-amd64-setup
Compression=lzma2
SolidCompression=yes
CloseApplications=no
DefaultGroupName=KaliumDrive
DisableProgramGroupPage=yes
WizardStyle=modern

[Tasks]
Name: "desktopicon"; Description: "Create a desktop shortcut"; Flags: unchecked

[Files]
Source: "{#Source}\*"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\KaliumDrive"; Filename: "{app}\kaliumdrive.exe"
Name: "{autodesktop}\KaliumDrive"; Filename: "{app}\kaliumdrive.exe"; Tasks: desktopicon

[Run]
Filename: "{app}\kaliumdrive.exe"; Description: "Launch KaliumDrive"; Flags: nowait postinstall skipifsilent runasoriginaluser

[Code]
function Running: Boolean;
var
  Locator, WMI, Processes: Variant;
begin
  Locator := CreateOleObject('WbemScripting.SWbemLocator');
  WMI := Locator.ConnectServer('.', 'root\CIMV2');
  Processes := WMI.ExecQuery('SELECT Name FROM Win32_Process WHERE Name="kaliumdrive.exe" OR Name="kaliumdrive-cli.exe" OR Name="gofileserver-sync.exe" OR Name="gofileserver-sync-cli.exe"');
  Result := Processes.Count > 0;
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  if Running then Result := 'Quit KaliumDrive and GoFileServer Sync before installing.';
end;

function InitializeUninstall: Boolean;
begin
  Result := not Running;
  if not Result then MsgBox('Quit KaliumDrive and GoFileServer Sync before uninstalling.', mbError, MB_OK);
end;

// Removes the Explorer navigation pane entries of the sync folders (client/file_manager_windows.go).
// HKCU64: the app is 64-bit, and Software\Classes\CLSID differs between the registry views.
procedure RemoveExplorerEntries;
var
  Names: TArrayOfString;
  NameSpace, Guid: String;
  I: Integer;
begin
  NameSpace := 'Software\Microsoft\Windows\CurrentVersion\Explorer\Desktop\NameSpace';
  if not RegGetSubkeyNames(HKCU64, NameSpace, Names) then exit;
  for I := 0 to GetArrayLength(Names) - 1 do
  begin
    Guid := Names[I];
    if (Length(Guid) = 38) and (Guid[1] = '{') and (Guid[38] = '}') and RegValueExists(HKCU64, NameSpace + '\' + Guid, 'KaliumDrive') then
    begin
      RegDeleteKeyIncludingSubkeys(HKCU64, 'Software\Classes\CLSID\' + Guid);
      RegDeleteKeyIncludingSubkeys(HKCU64, NameSpace + '\' + Guid);
      RegDeleteValue(HKCU64, 'Software\Microsoft\Windows\CurrentVersion\Explorer\HideDesktopIcons\NewStartPanel', Guid);
    end;
  end;
end;

procedure CurUninstallStepChanged(Step: TUninstallStep);
var
  Command: String;
  Key: String;
begin
  if Step = usUninstall then RemoveExplorerEntries;
  Key := 'Software\Microsoft\Windows\CurrentVersion\Run';
  if (Step = usUninstall) and RegQueryStringValue(HKCU, Key, 'dev.kaliumsoft.kaliumdrive', Command) then
    if CompareText(Command, ExpandConstant('"{app}\kaliumdrive.exe" --mygo-opened-at-login')) = 0 then
      RegDeleteValue(HKCU, Key, 'dev.kaliumsoft.kaliumdrive');
end;
