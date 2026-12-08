; Simplified Chinese translation: jrsoftware/issrc is-6_7_3,
; Files/Languages/Unofficial/ChineseSimplified.isl (maintainer Zhenghan Yang).
; Distributed under the Inno Setup License; see inno/LICENSE.txt.
; https://github.com/jrsoftware/issrc/tree/is-6_7_3/Files/Languages/Unofficial

[Setup]
AppId={{BC0B09C0-054D-45FD-B76E-FD1E838B4250}
AppName=Ktorium
AppVersion={#AppVersion}
AppPublisher=Kutinana
AppPublisherURL=https://ktory.ink
AppSupportURL=https://ktory.ink
VersionInfoVersion={#NumericVersion}
VersionInfoProductVersion={#NumericVersion}
VersionInfoTextVersion={#AppVersion}
VersionInfoProductTextVersion={#AppVersion}
PrivilegesRequired=lowest
DefaultDirName={autopf}\Ktorium
DisableProgramGroupPage=yes
DisableDirPage=auto
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
WizardStyle=modern
SetupIconFile={#IconDir}\Ktorium.ico
UninstallDisplayIcon={app}\Ktorium.exe
Compression=lzma2/max
SolidCompression=yes
CloseApplications=yes
RestartApplications=no
ChangesAssociations=yes
LanguageDetectionMethod=uilanguage
ShowLanguageDialog=no
UsePreviousLanguage=no
OutputDir={#OutputDir}
OutputBaseFilename={#OutputBaseFilename}

[Languages]
Name: "en"; MessagesFile: "compiler:Default.isl"
Name: "ja"; MessagesFile: "compiler:Languages\Japanese.isl"
Name: "zhcn"; MessagesFile: "inno\ChineseSimplified.isl"

[CustomMessages]
en.KtrType=Ktory script
ja.KtrType=Ktory 台本
zhcn.KtrType=Ktory 剧本

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked

[Files]
Source: "{#PayloadDir}\*"; DestDir: "{app}"; Flags: ignoreversion recursesubdirs createallsubdirs
Source: "{#IconDir}\ktr_document.ico"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\Ktorium"; Filename: "{app}\Ktorium.exe"
Name: "{autodesktop}\Ktorium"; Filename: "{app}\Ktorium.exe"; Tasks: desktopicon

[Run]
Filename: "{app}\Ktorium.exe"; Description: "{cm:LaunchProgram,Ktorium}"; Flags: postinstall nowait skipifsilent

[Registry]
Root: HKA; Subkey: "Software\Classes\Ktorium.ktr"; ValueType: string; ValueData: "{cm:KtrType}"; Flags: uninsdeletekey
Root: HKA; Subkey: "Software\Classes\Ktorium.ktr\DefaultIcon"; ValueType: string; ValueData: """{app}\ktr_document.ico"",0"
Root: HKA; Subkey: "Software\Classes\Ktorium.ktr\shell\open\command"; ValueType: string; ValueData: """{app}\Ktorium.exe"" ""%1"""
Root: HKA; Subkey: "Software\Classes\.ktr"; ValueType: string; ValueData: "Ktorium.ktr"; Check: ShouldAssociateKtr; Flags: uninsdeletevalue uninsdeletekeyifempty
Root: HKA; Subkey: "Software\Classes\.ktr\OpenWithProgids"; ValueType: string; ValueName: "Ktorium.ktr"; ValueData: ""; Flags: uninsdeletevalue uninsdeletekeyifempty
Root: HKA; Subkey: "Software\Classes\Applications\Ktorium.exe"; ValueType: string; ValueName: "FriendlyAppName"; ValueData: "Ktorium"; Flags: uninsdeletekey
Root: HKA; Subkey: "Software\Classes\Applications\Ktorium.exe\SupportedTypes"; ValueType: string; ValueName: ".ktr"; ValueData: ""
; Explorer keeps an "Open with" choice by file name (UserChoice = Applications\Ktorium.exe),
; e.g. from the portable ZIP. Point it at this installation so double-click still works.
Root: HKA; Subkey: "Software\Classes\Applications\Ktorium.exe\shell\open\command"; ValueType: string; ValueData: """{app}\Ktorium.exe"" ""%1"""
; With that choice Explorer takes the file icon from here, not from Ktorium.ktr.
Root: HKA; Subkey: "Software\Classes\Applications\Ktorium.exe\DefaultIcon"; ValueType: string; ValueData: """{app}\ktr_document.ico"",0"

[Code]
function ShouldAssociateKtr: Boolean;
var
  CurrentProgID: String;
begin
  Result := not RegQueryStringValue(HKCR, '.ktr', '', CurrentProgID)
    or (CurrentProgID = '') or (CompareText(CurrentProgID, 'Ktorium.ktr') = 0);
end;
