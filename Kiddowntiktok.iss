[Setup]
AppId=ClipDesk.TikTokBatch
AppName=Kiddowntiktok
AppVersion=2.2.1
DefaultDirName={localappdata}\Programs\Kiddowntiktok
DefaultGroupName=Kiddowntiktok
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
DisableWelcomePage=yes
DisableDirPage=yes
DisableProgramGroupPage=yes
DisableReadyMemo=yes
DisableFinishedPage=yes
SetupIconFile=kiddowntiktok.ico
UninstallDisplayIcon={app}\kiddowntiktok.ico
OutputDir=..\..\outputs
OutputBaseFilename=Kiddowntiktok-Setup
Compression=lzma2
SolidCompression=yes
CloseApplications=yes
AppMutex=Local\ClipDesk.Studio

[Files]
Source: "Kiddowntiktok.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "kiddowntiktok.ico"; DestDir: "{app}"; Flags: ignoreversion

Source: "ui\BeVietnamPro-OFL.txt"; DestDir: "{app}"; Flags: ignoreversion

[InstallDelete]
Type: files; Name: "{app}\tikwm.exe"
Type: files; Name: "{app}\ClipDesk.exe"
Type: files; Name: "{app}\clipdesk.ico"
Type: files; Name: "{userdesktop}\ClipDesk.lnk"
Type: files; Name: "{userprograms}\ClipDesk.lnk"
Type: files; Name: "{userprograms}\Gỡ cài đặt ClipDesk.lnk"

[UninstallDelete]
Type: filesandordirs; Name: "{userappdata}\ClipDesk"

[Icons]
Name: "{userprograms}\Kiddowntiktok"; Filename: "{app}\Kiddowntiktok.exe"; WorkingDir: "{app}"; IconFilename: "{app}\kiddowntiktok.ico"
Name: "{userdesktop}\Kiddowntiktok"; Filename: "{app}\Kiddowntiktok.exe"; WorkingDir: "{app}"; IconFilename: "{app}\kiddowntiktok.ico"
Name: "{userprograms}\Gỡ cài đặt Kiddowntiktok"; Filename: "{uninstallexe}"; WorkingDir: "{app}"
[Run]
Filename: "{app}\Kiddowntiktok.exe"; WorkingDir: "{app}"; Flags: nowait skipifsilent
