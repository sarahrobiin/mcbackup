' Put next to mcbackup.exe, then create a shortcut to this script.
' Runs without a console window; failures display a message.
Set fs = CreateObject("Scripting.FileSystemObject")
Set sh = CreateObject("WScript.Shell")
exe = fs.BuildPath(fs.GetParentFolderName(WScript.ScriptFullName), "mcbackup.exe")
code = sh.Run(Chr(34) & exe & Chr(34) & " --quiet --notify", 0, True)
If code <> 0 Then MsgBox "Snapshot failed. Close the world and run mcbackup in a terminal to see details.", 48, "MCBackup"
