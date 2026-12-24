# Finds Temp Monitor's taskbar icon the way a screen reader would, clicks it and
# prints its menu. Fails unless both show the temperatures in testdata/lhm.json.
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
Add-Type -Namespace Win -Name Mouse -MemberDefinition @'
[DllImport("user32.dll")] public static extern bool SetCursorPos(int x, int y);
[DllImport("user32.dll")] public static extern void mouse_event(uint flags, uint x, uint y, uint data, UIntPtr extra);
'@
$A = [System.Windows.Automation.AutomationElement]
$Scope = [System.Windows.Automation.TreeScope]
$All = [System.Windows.Automation.Condition]::TrueCondition

function Windows-Of($class) {
  $A::RootElement.FindAll($Scope::Children, (New-Object System.Windows.Automation.PropertyCondition $A::ClassNameProperty, $class))
}
function Click($e) {
  $r = $e.Current.BoundingRectangle
  [Win.Mouse]::SetCursorPos([int]($r.X + $r.Width / 2), [int]($r.Y + $r.Height / 2)) | Out-Null
  Start-Sleep -Milliseconds 300
  [Win.Mouse]::mouse_event(2, 0, 0, 0, [UIntPtr]::Zero); [Win.Mouse]::mouse_event(4, 0, 0, 0, [UIntPtr]::Zero)
  Start-Sleep 2
}
function Find-Icon {
  foreach ($class in "Shell_TrayWnd", "TopLevelWindowForOverflowXamlIsland", "NotifyIconOverflowWindow") {
    foreach ($w in Windows-Of $class) {
      foreach ($e in $w.FindAll($Scope::Descendants, $All)) {
        if ($e.Current.Name -like "*CPU 6*GPU 45*") { return $e }
        if ($e.Current.Name) { Write-Host "  [$class] $($e.Current.ClassName): $($e.Current.Name)" }
      }
    }
  }
}

$icon = Find-Icon
if (-not $icon) {
  Write-Host "Not on the taskbar itself; opening the hidden icons"
  foreach ($e in (Windows-Of "Shell_TrayWnd")[0].FindAll($Scope::Descendants, $All)) {
    if ($e.Current.Name -match "hidden icons|Notification Chevron") { Click $e; break }
  }
  $icon = Find-Icon
}
if (-not $icon) { throw "icon not found" }
"taskbar icon: $($icon.Current.Name)"
Click $icon
$items = foreach ($w in Windows-Of "#32768") { foreach ($e in $w.FindAll($Scope::Descendants, $All)) { $e.Current.Name } }
$items | Where-Object { $_ } | ForEach-Object { "menu: $_" }
foreach ($want in "GPU: 45*C", "SSD: 41*C", "Quit Temp Monitor") {
  if (-not ($items -like $want)) { throw "the menu lacks $want" }
}
