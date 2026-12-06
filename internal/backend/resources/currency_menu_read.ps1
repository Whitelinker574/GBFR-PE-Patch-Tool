# Invoked only on explicit refresh. Fixed input source; images never leave RAM.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
try {
    $games = @([Diagnostics.Process]::GetProcessesByName('granblue_fantasy_relink') | Where-Object {
        $_.SessionId -eq [Diagnostics.Process]::GetCurrentProcess().SessionId -and $_.MainWindowHandle -ne [IntPtr]::Zero
    })
    if ($games.Count -ne 1) { throw 'HUD_NO_GAME' }
    $game = $games[0]
    $hwnd = $game.MainWindowHandle
    Add-Type -AssemblyName System.Drawing,System.Runtime.WindowsRuntime
    Add-Type -Namespace GBFRHUD -Name Window -MemberDefinition @'
[System.Runtime.InteropServices.StructLayout(System.Runtime.InteropServices.LayoutKind.Sequential)] public struct Rect { public int x,y,w,h; }
[System.Runtime.InteropServices.DllImport("user32.dll")] public static extern bool SetProcessDPIAware();
[System.Runtime.InteropServices.DllImport("user32.dll")] public static extern bool GetClientRect(System.IntPtr h, out Rect rect);
[System.Runtime.InteropServices.DllImport("user32.dll")] public static extern bool PrintWindow(System.IntPtr h, System.IntPtr dc, uint flags);
[System.Runtime.InteropServices.DllImport("user32.dll")] public static extern bool IsIconic(System.IntPtr h);
[System.Runtime.InteropServices.DllImport("user32.dll")] public static extern uint GetWindowThreadProcessId(System.IntPtr h, out uint pid);
[System.Runtime.InteropServices.DllImport("kernel32.dll", CharSet=System.Runtime.InteropServices.CharSet.Unicode)] public static extern bool QueryFullProcessImageName(System.IntPtr h, uint flags, System.Text.StringBuilder name, ref int size);
[System.Runtime.InteropServices.DllImport("kernel32.dll")] public static extern System.IntPtr OpenProcess(uint access, bool inherit, int pid);
[System.Runtime.InteropServices.DllImport("kernel32.dll")] public static extern bool CloseHandle(System.IntPtr h);
'@
    [void][GBFRHUD.Window]::SetProcessDPIAware()
    # QUERY_LIMITED_INFORMATION only. Never open a VM read or write handle.
    $handle = [GBFRHUD.Window]::OpenProcess(0x1000,$false,$game.Id)
    if ($handle -eq [IntPtr]::Zero) { throw 'HUD_NO_GAME' }
    $name = New-Object Text.StringBuilder 32768
    $size = $name.Capacity
    if (![GBFRHUD.Window]::QueryFullProcessImageName($handle,0,$name,[ref]$size)) { throw 'HUD_NO_GAME' }
    if ((Get-FileHash -LiteralPath $name.ToString()).Hash -ne '@GAME211_SHA@') { throw 'HUD_BUILD' }

    function CheckWindow {
        [uint32]$owner = 0
        [void][GBFRHUD.Window]::GetWindowThreadProcessId($hwnd,[ref]$owner)
        if ($owner -ne $game.Id -or $game.HasExited) { throw 'HUD_NO_GAME' }
        if ([GBFRHUD.Window]::IsIconic($hwnd)) { throw 'HUD_MENU' }
    }
    function GrabBar {
        CheckWindow
        $rect = New-Object 'GBFRHUD.Window+Rect'
        if (![GBFRHUD.Window]::GetClientRect($hwnd,[ref]$rect) -or $rect.w -lt 1280 -or $rect.w -gt 4096 -or
            $rect.h -lt 720 -or [Math]::Abs($rect.w/$rect.h-16/9) -gt 0.015) { throw 'HUD_MENU' }
        $full = New-Object Drawing.Bitmap $rect.w,$rect.h
        try {
            $canvas = [Drawing.Graphics]::FromImage($full)
            try {
                $dc = $canvas.GetHdc()
                try { if (![GBFRHUD.Window]::PrintWindow($hwnd,$dc,3)) { throw 'HUD_MENU' } }
                finally { $canvas.ReleaseHdc($dc) }
            } finally { $canvas.Dispose() }
            CheckWindow
            $bar = New-Object Drawing.Bitmap 692,144
            $canvas = [Drawing.Graphics]::FromImage($bar)
            try {
                $left = [int][Math]::Floor($rect.w*0.73)
                $src = New-Object Drawing.Rectangle $left,0,($rect.w-$left),([int][Math]::Round($rect.h/10))
                $dst = New-Object Drawing.Rectangle 0,0,692,144
                $canvas.DrawImage($full,$dst,$src,[Drawing.GraphicsUnit]::Pixel)
            } finally { $canvas.Dispose() }
            return $bar
        } finally { $full.Dispose() }
    }
    # 9 x 9 RGB samples of the blue mastery emblem and the gold coin.
    function CheckEmblem($bar,$center,$encoded) {
        $refBytes = [Convert]::FromBase64String($encoded)
        $diff=0; $i=0
        for($y=77;$y -le 109;$y+=4) {
            for($x=$center-16;$x -le $center+16;$x+=4) {
                $p=$bar.GetPixel($x,$y)
                foreach($c in @($p.R,$p.G,$p.B)) { $diff += [Math]::Abs([int]$c-[int]$refBytes[$i]); $i++ }
            }
        }
        if ($diff/$i -gt 27) { throw 'HUD_MENU' }
    }
    $blue = 'N2i/U2F6Q3GCMo/URLX6SZnDXJiwVl94MmG3U110ELz/8v//I5HkptDmFmyqBWfFMbH6VV91Q3GF8///xef7Nq7q4Pb8O7//j8PsCmm7RXCBJI3NCWGaPsH1////////+f7/JpLRJIvTMYCbmv//8P//+f//////////////8f//7v//c///GpPjJH/HH33A9P//////////Q83/YLHdO3mJPXOCAGG4n9D2P8b65Pn/F3Ovyeb8UcL6QnKEVF53WM7/HZ7mDmSdndHxJIzKXs76Cbr/Vl1zNGO6UHOIfrfKit//TdD/GpvSQnOEU2B2P2Gx'
    $coin = 'NkJROURTPj09tKtt/f21koZqPUZRO0dVO0dVNUFQdmI3w7RrxrZwt6Rds51W/v7KOi8UOkZVPC8jva1owrV0uaVayr+DsptNqJFE+fe9OUZT1cuJu6toiG8q5N2d//SwhGIbrJNSs5xSQi8Y//u9l3szpZFGrJJD59ibqY0/qpFMrpdTTz0k29i5hGcngmIgjXMus5xZ9fCnm4I9inE2OSkYQDkytqNfdFISe1odfF4ho4lHvqtmsJhjNEFQNEJRTzYiwadpg2cnqZBSrJZa1cqPPDQsM0BQNEJSM0BQNjxEVj0eaFQ2QCgRMkBPMkBQMkBQ'
    $null=[Windows.Media.Ocr.OcrEngine,Windows.Foundation,ContentType=WindowsRuntime]
    $null=[Windows.Graphics.Imaging.BitmapDecoder,Windows.Graphics.Imaging,ContentType=WindowsRuntime]
    $asTask=[System.WindowsRuntimeSystemExtensions].GetMethods() | Where-Object { $_.Name -eq 'AsTask' -and $_.IsGenericMethod -and $_.GetGenericArguments().Count -eq 1 -and $_.GetParameters().Count -eq 1 -and $_.GetParameters()[0].ParameterType.Name -eq 'IAsyncOperation`1' } | Select-Object -First 1
    function Await($operation,$type) { $task=$asTask.MakeGenericMethod($type).Invoke($null,@($operation)); $task.Wait(); $task.Result }
    $engine=[Windows.Media.Ocr.OcrEngine]::TryCreateFromUserProfileLanguages()
    if (!$engine) { throw 'HUD_OCR' }
    function Digits($bar,$left,$width,$gold,$contrast) {
        $crop=$bar.Clone((New-Object Drawing.Rectangle $left,72,$width,42),[Drawing.Imaging.PixelFormat]::Format32bppArgb)
        $ms=New-Object IO.MemoryStream
        try {
            $n=0; $prev=$false; $first=$width; $last=-1
            for($x=0;$x -lt $width;$x++){
                $hits=0
                for($y=0;$y -lt 42;$y++){
                    $p=$crop.GetPixel($x,$y)
                    $digit=if($gold){$p.R -gt 140 -and $p.G -gt 110 -and ([int]$p.R-$p.B) -gt 45 -and ([int]$p.G-$p.B) -gt 25}else{$p.R -gt 174 -and $p.G -gt 205 -and $p.B -gt 220}
                    if($digit){$hits++}
                    if($contrast){if($digit){$crop.SetPixel($x,$y,[Drawing.Color]::Black)}else{$crop.SetPixel($x,$y,[Drawing.Color]::White)}}
                }
                $has=$hits -ge 2
                if($has){$first=[Math]::Min($first,$x); $last=$x}
                if($has -and !$prev){$n++}
                if($has -and ($x -lt 2 -or $x -ge $width-2)){throw 'HUD_MENU'}
                $prev=$has
            }
            if($n -lt 1 -or $n -gt 10){throw 'HUD_MENU'}
            $tight=$crop.Clone((New-Object Drawing.Rectangle ($first-2),0,($last-$first+5),42),[Drawing.Imaging.PixelFormat]::Format32bppArgb)
            try {$tight.Save($ms,[Drawing.Imaging.ImageFormat]::Png)} finally {$tight.Dispose()}
            $ms.Position=0
            $stream=[System.IO.WindowsRuntimeStreamExtensions]::AsRandomAccessStream($ms)
            try {
                $decoder=Await ([Windows.Graphics.Imaging.BitmapDecoder]::CreateAsync($stream)) ([Windows.Graphics.Imaging.BitmapDecoder])
                $bitmap=Await ($decoder.GetSoftwareBitmapAsync()) ([Windows.Graphics.Imaging.SoftwareBitmap])
                try {$result=Await ($engine.RecognizeAsync($bitmap)) ([Windows.Media.Ocr.OcrResult])} finally {$bitmap.Dispose()}
            } finally {$stream.Dispose()}
            $text=$result.Text.Trim()
            if($text -notmatch '^(0|[1-9][0-9]{0,9})$' -or $text.Length -ne $n -or [long]$text -gt [int]::MaxValue){throw 'HUD_MENU'}
            return [int]$text
        } finally {$ms.Dispose(); $crop.Dispose()}
    }
    function ReadFrame($contrast){
        $bar=GrabBar
        try {
            CheckEmblem $bar 84 $blue
            CheckEmblem $bar 368 $coin
            $msp=Digits $bar 114 223 $false $contrast
            $gold=Digits $bar 394 296 $true $contrast
            return @{rupees=$gold; msp=$msp}
        } finally {$bar.Dispose()}
    }
    $first=ReadFrame $false
    $second=ReadFrame $true
    CheckWindow
    if($first.rupees -ne $second.rupees -or $first.msp -ne $second.msp){throw 'HUD_MENU'}
    $second | ConvertTo-Json -Compress
} catch {
    $code=$_.Exception.Message
    if($code -notin @('HUD_NO_GAME','HUD_MENU','HUD_BUILD','HUD_OCR')){$code='HUD_UNAVAILABLE'}
    @{error=$code} | ConvertTo-Json -Compress
} finally {
    if ($handle -and $handle -ne [IntPtr]::Zero){[void][GBFRHUD.Window]::CloseHandle($handle)}
}
