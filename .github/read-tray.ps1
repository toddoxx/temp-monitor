# Finds Temp Monitor's taskbar icon the way a screen reader would, clicks it and
# prints its menu. Fails unless both show the temperatures in testdata/lhm.json.
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
Add-Type -Namespace Win -Name Mouse -MemberDefinition @'
[DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
[DllImport("user32.dll")] public static extern void mouse_event(uint flags, uint x, uint y, uint data, UIntPtr extra);
[DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr FindWindowW(string cls, IntPtr title);
[DllImport("user32.dll")] public static extern bool IsWindowVisible(IntPtr w);
[DllImport("user32.dll")] public static extern IntPtr SendMessageW(IntPtr w, uint msg, IntPtr a, IntPtr b);
[DllImport("user32.dll")] public static extern int GetMenuItemCount(IntPtr menu);
[DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern int GetMenuStringW(IntPtr menu, uint item, System.Text.StringBuilder text, int size, uint flags);
'@
$A = [System.Windows.Automation.AutomationElement]
$Scope = [System.Windows.Automation.TreeScope]
$All = [System.Windows.Automation.Condition]::TrueCondition

function Windows-Of($class) {
  $A::RootElement.FindAll($Scope::Children, (New-Object System.Windows.Automation.PropertyCondition $A::ClassNameProperty, $class))
}
function Click($e, $down = 2, $up = 4) {
  $r = $e.Current.BoundingRectangle
  Write-Host "  clicking at $r"
  [Win.Mouse]::SetCursorPos([int]($r.X + $r.Width / 2), [int]($r.Y + $r.Height / 2)) | Out-Null
  Start-Sleep -Milliseconds 500
  [Win.Mouse]::mouse_event($down, 0, 0, 0, [UIntPtr]::Zero); [Win.Mouse]::mouse_event($up, 0, 0, 0, [UIntPtr]::Zero)
}
# The items of the popup menu that is open, waiting up to 4 seconds for one.
function Read-Menu {
  foreach ($try in 1..20) {
    $w = [Win.Mouse]::FindWindowW("#32768", [IntPtr]::Zero)
    if ($w -ne [IntPtr]::Zero -and [Win.Mouse]::IsWindowVisible($w)) {
      $menu = [Win.Mouse]::SendMessageW($w, 0x1E1, [IntPtr]::Zero, [IntPtr]::Zero) # MN_GETHMENU
      foreach ($i in 0..([Win.Mouse]::GetMenuItemCount($menu) - 1)) {
        $t = New-Object System.Text.StringBuilder 200
        [Win.Mouse]::GetMenuStringW($menu, $i, $t, 200, 0x400) | Out-Null
        if ($t.Length) { $t.ToString() }
      }
      return
    }
    Start-Sleep -Milliseconds 200
  }
}
function Find-Icon {
  foreach ($class in "Shell_TrayWnd", "TopLevelWindowForOverflowXamlIsland", "NotifyIconOverflowWindow") {
    foreach ($w in Windows-Of $class) {
      foreach ($e in $w.FindAll($Scope::Descendants, $All)) {
        if ($e.Current.Name -like "*CPU 6*GPU 45*") { return $e }
      }
    }
  }
}

$icon = Find-Icon
if (-not $icon) {
  Write-Host "Not on the taskbar itself; opening the hidden icons"
  foreach ($e in (Windows-Of "Shell_TrayWnd")[0].FindAll($Scope::Descendants, $All)) {
    if ($e.Current.Name -match "hidden icons|Notification Chevron") { Click $e; Start-Sleep 2; break }
  }
  $icon = Find-Icon
}
if (-not $icon) { throw "icon not found" }
"taskbar icon: $($icon.Current.Name)"
Click $icon
$items = @(Read-Menu)
if (-not $items) {
  Write-Host "A left click opened no menu; trying a right click"
  $leftFailed = $true
  if (-not ($icon = Find-Icon)) {
    Write-Host "the hidden icons closed: opening them again"
    foreach ($e in (Windows-Of "Shell_TrayWnd")[0].FindAll($Scope::Descendants, $All)) {
      if ($e.Current.Name -match "hidden icons") { Click $e; Start-Sleep 2; break }
    }
    $icon = Find-Icon
  }
  Click $icon 8 16
  $items = @(Read-Menu)
}
$items | ForEach-Object { "menu: $_" }
foreach ($want in "CPU: 62*C", "GPU: 45*C", "SSD: 41*C", "Quit Temp Monitor") {
  if (-not ($items -like $want)) { throw "the menu lacks $want" }
}
if ($leftFailed) { throw "a left click does not open the menu" }
