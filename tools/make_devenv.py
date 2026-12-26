"""Creates a fake Windows-like profile for testing Jarvis's UI on non-Windows machines."""
import os, json, time, sys
BASE = sys.argv[1] if len(sys.argv) > 1 else '/tmp/jenv'
R = BASE + '/C'; H = R + '/Users/Mark'
def w(p, size=0, age_days=0, content=None):
    os.makedirs(os.path.dirname(p), exist_ok=True)
    with open(p, 'wb') as f:
        if content is not None: f.write(content)
        else: f.write(os.urandom(min(size, 65536)) + b'\0' * max(0, size - 65536))
    if age_days:
        t = time.time() - age_days * 86400; os.utime(p, (t, t))
dl = H + '/Downloads'
for n, s, a in [('DaVinci_Resolve_19.1_Windows.exe', 3_000_000, 95), ('Premiere_Pro_Set-Up.exe', 2_000_000, 40), ('Zoom_Installer.msi', 800_000, 120),
  ('Ayurveda Alive - Episode 3 Script.docx', 45_000, 3), ('Invoice-Sukhavati-2026-10.pdf', 120_000, 20), ('Bali retreat brochure.pdf', 2_400_000, 60),
  ('IMG_4021.JPG', 3_100_000, 10), ('IMG_4022.JPG', 2_900_000, 10), ('podcast-intro.mp3', 4_200_000, 12), ('B-roll forest.mov', 25_000_000, 30),
  ('Fonts Pack.zip', 1_500_000, 50), ('Morning Routine thumbnail.png', 900_000, 6), ('Book2 chapter notes.txt', 8_000, 2), ('clip-export.mp4.crdownload', 5_000_000, 14),
  ('LUT pack.zip', 600_000, 45), ('random.xyz', 1000, 30)]:
    w(f'{dl}/{n}', s, a)
w(dl + '/LUT pack/Film.cube', 2000, 40)
shared = os.urandom(300_000)
w(H + '/Videos/Ayurveda Alive/Ep3/Interview A.mp4', content=shared, age_days=20)
w(H + '/Desktop/Interview A - Copy.mp4', content=shared, age_days=5)
w(dl + '/Interview A (1).mp4', content=shared, age_days=4)
w(H + '/Videos/Ayurveda Alive/Ep3/Ep3 edit.prproj', 300_000, 1)
w(H + '/Videos/Ayurveda Alive/Ep3/Ep3 titles.aep', 500_000, 2)
w(H + '/Documents/Book 2/Chapter 1.docx', 60_000, 15); w(H + '/Documents/Book 2/Chapter 2.docx', 62_000, 8)
w(H + '/Documents/Old/2019 tax receipts.pdf', 300_000, 2000)
os.makedirs(H + '/Documents/Empty project/Assets', exist_ok=True)
os.makedirs(H + '/Music', exist_ok=True); w(H + '/Pictures/Retreat/sunrise.jpg', 1_200_000, 100)
w(H + '/AppData/Local/Temp/tmp8812.tmp', 2_000_000, 5); w(H + '/AppData/Local/Temp/old-setup/x.dat', 1_000_000, 10); w(H + '/AppData/Local/Temp/fresh.tmp', 1000, 0)
w(H + '/AppData/Roaming/Adobe/Common/Media Cache Files/clip.cfa', 8_000_000, 3)
w(H + '/AppData/Local/Google/Chrome/User Data/Default/Cache/Cache_Data/f_0001', 3_000_000, 1)
w(H + '/AppData/Local/NVIDIA/DXCache/a.bin', 1_500_000, 2)
w(R + '/Windows/System32/kernel32.dll', 1000)
PF = R + '/Program Files'
w(PF + '/Adobe/Adobe After Effects 2025/Support Files/AfterFX.exe', 2_000_000)
w(PF + '/Adobe/Adobe After Effects 2025/Support Files/Plug-ins/Red Giant/Universe.aex', 4_000_000)
w(PF + '/Adobe/Adobe After Effects 2025/Support Files/Scripts/ScriptUI Panels/Duik Angela.jsxbin', 900_000)
w(PF + '/Adobe/Adobe After Effects 2025/Support Files/Scripts/rd_GimmePropPath.jsx', 20_000)
w(PF + '/Adobe/Common/Plug-ins/7.0/MediaCore/Red Giant/Magic Bullet Looks.aex', 6_000_000)
w(PF + '/Adobe/Common/Plug-ins/7.0/MediaCore/Red Giant/Universe.aex', 4_000_000)
w(PF + '/Adobe/Common/Plug-ins/7.0/MediaCore/FilmConvert/FilmConvertNitrate.aex', 3_000_000)
w(PF + '/Adobe/Adobe Premiere Pro 2025/Adobe Premiere Pro.exe', 3_000_000)
w(PF + '/Common Files/OFX/Plugins/Sapphire.ofx.bundle/Contents/Win64/Sapphire.ofx', 5_000_000)
w(PF + '/Common Files/OFX/Plugins/Sapphire.ofx.bundle/Contents/Info.plist', content=b'<plist><dict><key>CFBundleShortVersionString</key><string>2025.0.1</string></dict></plist>')
w(PF + '/Common Files/OFX/Plugins/NeatVideo5.ofx.bundle/Contents/Win64/NeatVideo5.ofx', 2_000_000)
w(PF + '/Common Files/VST3/FabFilter Pro-Q 3.vst3', 3_000_000)
w(PF + '/Common Files/VST3/iZotope RX 10 De-noise.vst3', 4_000_000)
cep = PF + '/Common Files/Adobe/CEP/extensions/com.motionbro.panel'
w(cep + '/CSXS/manifest.xml', content=b'<ExtensionManifest ExtensionBundleId="com.motionbro.panel" ExtensionBundleName="Motion Bro" ExtensionBundleVersion="4.2.1"><ExecutionEnvironment><HostList><Host Name="AEFT" Version="[18.0,99.9]"/><Host Name="PPRO" Version="[18.0,99.9]"/></HostList></ExecutionEnvironment></ExtensionManifest>')
w(cep + '/index.html', 1000)
PD = R + '/ProgramData/Blackmagic Design/DaVinci Resolve/Support'
w(PD + '/LUT/Film Looks/Rec709 Kodak 2383 D65.cube', 90_000); w(PD + '/LUT/Blackmagic Design/Blackmagic 4.6K Film to Rec709.cube', 90_000)
w(H + '/AppData/Roaming/Blackmagic Design/DaVinci Resolve/Support/Fusion/Templates/Edit/Titles/Lower Third Clean.setting', 8_000)
w(R + '/Program Files/Old Codec Pack/codec.dll', 2_000_000, 400)
w(R + '/ProgramData/OldScreenRecorder/settings.ini', 2_000, 500)
os.makedirs(H + '/AppData/Roaming/Microsoft/Windows/Start Menu/Programs/Adobe', exist_ok=True)
for n in ['Adobe After Effects 2025', 'Adobe Premiere Pro 2025', 'DaVinci Resolve', 'Google Chrome', 'Zoom Workplace', 'VLC media player', 'Uninstall VLC']:
    w(H + f'/AppData/Roaming/Microsoft/Windows/Start Menu/Programs/{n}.lnk', 1000)
apps = [dict(key='HKLM\\AE25', name='Adobe After Effects 2025', version='25.0.1', publisher='Adobe Inc.', installLocation=PF + '/Adobe/Adobe After Effects 2025', installDate='2026-09-03', estimatedSizeKb=4900000, source='HKLM'),
 dict(key='HKLM\\PR25', name='Adobe Premiere Pro 2025', version='25.0', publisher='Adobe Inc.', installLocation=PF + '/Adobe/Adobe Premiere Pro 2025', installDate='2026-09-03', estimatedSizeKb=6100000, source='HKLM'),
 dict(key='HKLM\\Resolve', name='DaVinci Resolve', version='19.1.0', publisher='Blackmagic Design', installLocation=PF + '/Blackmagic Design/DaVinci Resolve', installDate='2026-08-10', estimatedSizeKb=3800000, source='HKLM'),
 dict(key='HKLM\\Chrome', name='Google Chrome', version='142.0.7444.60', publisher='Google LLC', source='HKLM'),
 dict(key='HKCU\\Zoom', name='Zoom Workplace', version='6.5.3', publisher='Zoom Communications, Inc.', installDate='2026-10-21', estimatedSizeKb=420000, source='HKCU'),
 dict(key='HKLM\\RedGiant', name='Maxon App (Red Giant)', version='2025.2', publisher='Maxon', source='HKLM'),
 dict(key='HKLM\\FilmConvert', name='FilmConvert Nitrate', version='3.47', publisher='FilmConvert', source='HKLM'),
 dict(key='HKLM\\Sapphire', name='Boris FX Sapphire', version='2025.0.1', publisher='Boris FX', source='HKLM'),
 dict(key='HKLM\\NeatVideo', name='Neat Video 5 OFX', version='5.7', publisher='ABSoft', source='HKLM'),
 dict(key='HKLM\\FabFilter', name='FabFilter Pro-Q 3', version='3.24', publisher='FabFilter', source='HKLM'),
 dict(key='HKLM\\iZotope', name='iZotope RX 10', version='10.4', publisher='iZotope, Inc.', source='HKLM'),
 dict(key='HKLM\\MotionBro', name='Motion Bro', version='4.2.1', publisher='Motion Bro', source='HKLM'),
 dict(key='HKLM\\VLC', name='VLC media player', version='3.0.21', publisher='VideoLAN', source='HKLM'),
 dict(key='HKLM\\7zip', name='7-Zip 24.08 (x64)', version='24.08', publisher='Igor Pavlov', source='HKLM'),
 dict(key='HKLM\\Codec', name='Old Codec Pack', version='12.1', publisher='Codec Guys', installLocation=R + '/Program Files/Old Codec Pack', source='HKLM')]
json.dump(apps, open(BASE + '/apps.json', 'w'))
json.dump([a for a in apps if a['key'] != 'HKLM\\Codec'] + [dict(key='HKLM\\Descript', name='Descript', version='98.1', publisher='Descript, Inc.', installDate='2026-11-14', source='HKLM')], open(BASE + '/apps2.json', 'w'))
st = [dict(id='Registry: Run (current user)|OneDrive', name='OneDrive', command='"C:\\Users\\Mark\\AppData\\Local\\Microsoft\\OneDrive\\OneDrive.exe" /background', exe='C:\\Users\\Mark\\AppData\\Local\\Microsoft\\OneDrive\\OneDrive.exe', source='Registry: Run (current user)', location='HKCU\\Software\\Microsoft\\Windows\\CurrentVersion\\Run', scope='user', enabled=True, publisher='Microsoft Corporation', exeExists=True, exeSize=48000000),
 dict(id='Registry: Run (all users)|SecurityHealth', name='SecurityHealth', command='%windir%\\system32\\SecurityHealthSystray.exe', exe='C:\\Windows\\system32\\SecurityHealthSystray.exe', source='Registry: Run (all users)', location='HKLM\\SOFTWARE\\Microsoft\\Windows\\CurrentVersion\\Run', scope='machine', requiresAdmin=True, enabled=True, publisher='Microsoft Corporation', exeExists=True, exeSize=110000),
 dict(id='Registry: Run (current user)|Zoom', name='Zoom', command='"C:\\Users\\Mark\\AppData\\Roaming\\Zoom\\bin\\Zoom.exe" --autostart', exe='C:\\Users\\Mark\\AppData\\Roaming\\Zoom\\bin\\Zoom.exe', source='Registry: Run (current user)', location='HKCU\\...\\Run', scope='user', enabled=True, publisher='Zoom Communications, Inc.', exeExists=True, exeSize=410000),
 dict(id='Registry: Run (all users)|AdobeGCInvoker', name='AdobeGCInvoker-1.0', command='"C:\\Program Files (x86)\\Common Files\\Adobe\\AdobeGCClient\\AGCInvokerUtility.exe"', source='Registry: Run (all users)', location='HKLM\\...\\Run', scope='machine', requiresAdmin=True, enabled=False, publisher='Adobe Inc.', exeExists=True, exeSize=320000),
 dict(id='Startup folder (current user)|Spotify.lnk', name='Spotify', command='C:\\Users\\Mark\\...\\Startup\\Spotify.lnk', source='Startup folder (current user)', location='...Startup', scope='user', enabled=True, exeExists=True, exeSize=2000),
 dict(id='Registry: Run (current user)|RtkAudUService', name='RtkAudUService', command='"C:\\Windows\\System32\\RtkAudUService64.exe" -background', source='Registry: Run (current user)', location='HKCU\\...\\Run', scope='user', enabled=True, publisher='Realtek Semiconductor', exeExists=True, exeSize=1600000)]
json.dump(st, open(BASE + '/startup.json', 'w'))
print('dev environment ready at', BASE)
