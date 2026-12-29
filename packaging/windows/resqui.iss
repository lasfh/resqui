#ifndef MyAppVersion
  #define MyAppVersion "0.1.0"
#endif
#ifndef MyAppArch
  #define MyAppArch "x64compatible"
#endif
#ifndef MyBinPath
  #define MyBinPath "..\..\bin\resqui.exe"
#endif
#ifndef MyOutDir
  #define MyOutDir "..\..\dist"
#endif
#ifndef MyOutName
  #define MyOutName "resqui-0.1.0-windows-amd64-setup"
#endif

[Setup]
AppId={{8F6C6C14-2B8D-4F8B-A14E-8F7E3D5A9201}
AppName=Resqui
AppVersion={#MyAppVersion}
AppVerName=Resqui {#MyAppVersion}
AppPublisher=Resqui
AppPublisherURL=https://resqui.com
AppSupportURL=https://resqui.com
AppUpdatesURL=https://github.com/lasfh/resqui/releases
DefaultDirName={autopf}\Resqui
DefaultGroupName=Resqui
AllowNoIcons=yes
LicenseFile=..\..\LICENSE
OutputDir={#MyOutDir}
OutputBaseFilename={#MyOutName}
SetupIconFile=resqui.ico
UninstallDisplayIcon={app}\resqui.exe
Compression=lzma2/max
SolidCompression=yes
WizardStyle=modern
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
ArchitecturesAllowed={#MyAppArch}
ArchitecturesInstallIn64BitMode={#MyAppArch}
ChangesEnvironment=yes
CloseApplications=yes

[Languages]
Name: "brazilianportuguese"; MessagesFile: "compiler:Languages\BrazilianPortuguese.isl"
Name: "english"; MessagesFile: "compiler:Default.isl"
Name: "spanish"; MessagesFile: "compiler:Languages\Spanish.isl"

[CustomMessages]
brazilianportuguese.AddToPathTask=Adicionar o Resqui ao PATH do usuário (necessário para CLI e MCP)
english.AddToPathTask=Add Resqui to user PATH (recommended for CLI and MCP)
spanish.AddToPathTask=Agregar Resqui al PATH del usuario (recomendado para CLI y MCP)
brazilianportuguese.LaunchAfterInstall=Abrir o Resqui
english.LaunchAfterInstall=Launch Resqui
spanish.LaunchAfterInstall=Abrir Resqui

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked
Name: "addtopath"; Description: "{cm:AddToPathTask}"; GroupDescription: "{cm:AdditionalIcons}"

[Files]
Source: "{#MyBinPath}"; DestDir: "{app}"; DestName: "resqui.exe"; Flags: ignoreversion
Source: "resqui.ico"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\..\LICENSE"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\Resqui"; Filename: "{app}\resqui.exe"; Parameters: "-open"; IconFilename: "{app}\resqui.ico"
Name: "{autodesktop}\Resqui"; Filename: "{app}\resqui.exe"; Parameters: "-open"; IconFilename: "{app}\resqui.ico"; Tasks: desktopicon

[Run]
Filename: "{app}\resqui.exe"; Parameters: "-open"; Description: "{cm:LaunchAfterInstall}"; Flags: nowait postinstall skipifsilent

[Code]
const
  EnvKey = 'Environment';

function NormalizeDir(const S: string): string;
begin
  Result := RemoveBackslashUnlessRoot(Trim(S));
end;

function PathContains(const CurrentPath, Dir: string): Boolean;
var
  P, Target, Entry: string;
  SepPos: Integer;
begin
  Result := False;
  P := CurrentPath;
  Target := Lowercase(NormalizeDir(Dir));
  while P <> '' do
  begin
    SepPos := Pos(';', P);
    if SepPos > 0 then
    begin
      Entry := Copy(P, 1, SepPos - 1);
      Delete(P, 1, SepPos);
    end
    else
    begin
      Entry := P;
      P := '';
    end;
    if Lowercase(NormalizeDir(Entry)) = Target then
    begin
      Result := True;
      Exit;
    end;
  end;
end;

function RemoveFromPathString(const CurrentPath, Dir: string): string;
var
  P, Target, Entry, OutPath: string;
  SepPos: Integer;
begin
  P := CurrentPath;
  Target := Lowercase(NormalizeDir(Dir));
  OutPath := '';
  while P <> '' do
  begin
    SepPos := Pos(';', P);
    if SepPos > 0 then
    begin
      Entry := Copy(P, 1, SepPos - 1);
      Delete(P, 1, SepPos);
    end
    else
    begin
      Entry := P;
      P := '';
    end;
    if (Trim(Entry) <> '') and (Lowercase(NormalizeDir(Entry)) <> Target) then
    begin
      if OutPath <> '' then
        OutPath := OutPath + ';';
      OutPath := OutPath + Entry;
    end;
  end;
  Result := OutPath;
end;

procedure AddDirToUserPath(const Dir: string);
var
  CurrentPath: string;
begin
  if not RegQueryStringValue(HKEY_CURRENT_USER, EnvKey, 'Path', CurrentPath) then
    CurrentPath := '';
  if PathContains(CurrentPath, Dir) then
    Exit;
  if (CurrentPath <> '') and (CurrentPath[Length(CurrentPath)] <> ';') then
    CurrentPath := CurrentPath + ';';
  CurrentPath := CurrentPath + NormalizeDir(Dir);
  RegWriteExpandStringValue(HKEY_CURRENT_USER, EnvKey, 'Path', CurrentPath);
end;

procedure RemoveDirFromUserPath(const Dir: string);
var
  CurrentPath, UpdatedPath: string;
begin
  if not RegQueryStringValue(HKEY_CURRENT_USER, EnvKey, 'Path', CurrentPath) then
    Exit;
  UpdatedPath := RemoveFromPathString(CurrentPath, Dir);
  if UpdatedPath <> CurrentPath then
    RegWriteExpandStringValue(HKEY_CURRENT_USER, EnvKey, 'Path', UpdatedPath);
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if (CurStep = ssPostInstall) and WizardIsTaskSelected('addtopath') then
    AddDirToUserPath(ExpandConstant('{app}'));
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usPostUninstall then
    RemoveDirFromUserPath(ExpandConstant('{app}'));
end;
