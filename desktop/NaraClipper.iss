; SPDX-License-Identifier: AGPL-3.0-only
; Copyright (c) 2026 Rekanara Digital Labs
; Windows installer for the desktop app (M9c). Built by desktop/build.py:
;   iscc /DVersion=1.2.0 /DStage=dist\stage-win /DOut=dist /DName=nara-clipper-1.2.0-windows-x64 NaraClipper.iss
; Per user, no admin rights, no certificate (beta, D53).

[Setup]
AppId={{82AE2524-15A9-4AC5-A65B-5F0414C76A8D}
AppName=Nara Clipper
AppVersion={#Version}
AppPublisher=Rekanara Digital Labs
AppPublisherURL=https://github.com/rekanara/nara-clipper
DefaultDirName={localappdata}\Programs\NaraClipper
DefaultGroupName=Nara Clipper
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0.19045
OutputDir={#Out}
OutputBaseFilename={#Name}
SetupIconFile=icons\app.ico
UninstallDisplayIcon={app}\NaraClipper.exe
LicenseFile=..\LICENSE
Compression=lzma2/max
SolidCompression=yes
WizardStyle=modern

[Languages]
Name: "en"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; Flags: unchecked
Name: "autostart"; Description: "Start Nara Clipper when I sign in to Windows"; Flags: unchecked

[Files]
Source: "{#Stage}\*"; DestDir: "{app}"; Flags: recursesubdirs createallsubdirs ignoreversion

[Icons]
Name: "{autoprograms}\Nara Clipper"; Filename: "{app}\NaraClipper.exe"
Name: "{autodesktop}\Nara Clipper"; Filename: "{app}\NaraClipper.exe"; Tasks: desktopicon
Name: "{userstartup}\Nara Clipper"; Filename: "{app}\NaraClipper.exe"; Tasks: autostart

[Run]
Filename: "{app}\NaraClipper.exe"; Description: "{cm:LaunchProgram,Nara Clipper}"; Flags: nowait postinstall skipifsilent

[UninstallRun]
; Stop the app and its database first, or their files stay locked.
Filename: "{app}\NaraClipper.exe"; Parameters: "--quit"; Flags: runhidden waituntilterminated; RunOnceId: "QuitApp"

[Code]
// An update stops the running app before replacing its files.
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  Code: Integer;
begin
  if FileExists(ExpandConstant('{app}\NaraClipper.exe')) then
    Exec(ExpandConstant('{app}\NaraClipper.exe'), '--quit', '', SW_HIDE, ewWaitUntilTerminated, Code);
  Result := '';
end;

// Videos, clips and the database live apart from the program; ask before deleting them.
procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
var
  Data: String;
begin
  Data := ExpandConstant('{localappdata}\NaraClipper');
  if (CurUninstallStep = usPostUninstall) and DirExists(Data) and not UninstallSilent then
    if MsgBox('Also delete your Nara Clipper data (videos, clips and database) in ' + Data + '?' #13#10 +
              'This cannot be undone.', mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES then
      DelTree(Data, True, True, True);
end;
