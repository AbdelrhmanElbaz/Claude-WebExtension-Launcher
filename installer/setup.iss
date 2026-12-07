; Inno Setup script for the Windows installer (Setup.exe). Built by build-windows.ps1:
;   ISCC.exe /DAppVersion=4.4.0 /DExePath=... /DIconPath=... /DOutDir=... installer\setup.iss
;
; It puts the launcher where it installs itself anyway (%LOCALAPPDATA%\ClaudeWebExtLauncher,
; see installedLauncher in install_windows.go), adds the Start menu entry under the name the
; launcher uses for its own (so they're one and the same file), and starts it. No admin
; rights are needed. Claude itself and the extensions are downloaded by the launcher on
; its first run.
;
; There's deliberately no Inno uninstaller: the launcher registers itself under Settings >
; Apps > Installed apps on its first start, with an Uninstall button that runs its own
; (--uninstall) which also removes the patched Claude and the shortcuts.

#ifndef AppVersion
  #define AppVersion "0.0.0"
#endif
#ifndef ExePath
  #error ExePath must be defined (the launcher exe to install)
#endif
#ifndef IconPath
  #define IconPath "..\resources\icons\app.ico"
#endif
#ifndef OutDir
  #define OutDir "..\builds"
#endif

#define AppName "Claude Desktop (Extended)"
#define ExeName "Claude_WebExtension_Launcher.exe"

[Setup]
AppId={{6F0B8E2A-52D4-4C1B-9B7A-3E8C1D4A9F17}
AppName={#AppName}
AppVersion={#AppVersion}
AppVerName={#AppName} {#AppVersion}
AppPublisher=AbdelrhmanElbaz
AppPublisherURL=https://github.com/AbdelrhmanElbaz/Claude-WebExtension-Launcher
DefaultDirName={localappdata}\ClaudeWebExtLauncher
DisableDirPage=yes
DisableProgramGroupPage=yes
DisableReadyPage=yes
PrivilegesRequired=lowest
Uninstallable=no
CloseApplications=yes
RestartApplications=no
OutputDir={#OutDir}
OutputBaseFilename=Claude_WebExtension_Launcher-{#AppVersion}-Setup
SetupIconFile={#IconPath}
WizardStyle=modern
Compression=lzma2/max
SolidCompression=yes
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
VersionInfoVersion={#AppVersion}
VersionInfoDescription={#AppName} setup

[Tasks]
Name: "desktopicon"; Description: "Create a &desktop shortcut"; GroupDescription: "Shortcuts:"; Flags: unchecked

[Files]
Source: "{#ExePath}"; DestDir: "{app}"; DestName: "{#ExeName}"; Flags: ignoreversion

[Icons]
Name: "{userprograms}\{#AppName}"; Filename: "{app}\{#ExeName}"; WorkingDir: "{app}"; Comment: "{#AppName}"
Name: "{userdesktop}\{#AppName}"; Filename: "{app}\{#ExeName}"; WorkingDir: "{app}"; Comment: "{#AppName}"; Tasks: desktopicon

[Run]
Filename: "{app}\{#ExeName}"; WorkingDir: "{app}"; Description: "Launch {#AppName}"; Flags: nowait postinstall skipifsilent
