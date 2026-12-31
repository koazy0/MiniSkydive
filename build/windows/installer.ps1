# SPDX-License-Identifier: Apache-2.0
# Build a per-user x64 MSI using Windows Installer and MakeCab.
[CmdletBinding()]
param(
    [string]$OutputDirectory,
    [switch]$TestPackage,
    [switch]$TestUpgrade
)
$ErrorActionPreference = 'Stop'
$root = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..\..')).Path
if (!$OutputDirectory) { $OutputDirectory = Join-Path $root 'bin' }
$dest = [IO.Directory]::CreateDirectory($OutputDirectory).FullName
$stage = [IO.Directory]::CreateDirectory((Join-Path $dest ('.msi-' + [Guid]::NewGuid().ToString('N')))).FullName
$name = 'MiniSkydive-Go'
$release = (Get-Content -Raw -LiteralPath "$root\frontend\package.json" | ConvertFrom-Json).version
$version = ($release -split '-')[0]
$upgrade = '{F5055774-559A-46EE-BF3D-C8A02CFF0067}'
$component = '{33F2457D-82F1-4B77-8426-E8463C60D502}'
if ($TestUpgrade -and !$TestPackage) { throw 'TestUpgrade requires TestPackage' }
if ($TestPackage) {
    $name = 'MiniSkydive-InstallerLab'
    $upgrade = '{17943C51-7EFF-4D62-89F0-FE82F482DFCF}'
    $component = '{035D736D-2166-4FE0-8A00-13A189DB71CC}'
    if ($TestUpgrade) { $version = '1.0.1' }
    $release = $version
}
$product = [Guid]::NewGuid().ToString('B').ToUpperInvariant()
$target = Join-Path $dest "$name-$release-windows-x64.msi"
$wi = New-Object -ComObject WindowsInstaller.Installer
$tables = @{}
function Invoke-InstallerQuery([string]$sql, $record=$null) {
    $view = $db.OpenView($sql)
    try { if ($null -eq $record) { $view.Execute() } else { $view.Execute($record) } }
    catch { $detail=$wi.LastErrorRecord(); if($detail){ Write-Output $detail.FormatText() }; throw "Query failed: $sql. $_" }
    finally { $view.Close(); [void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($view) }
}
function New-InstallerTable([string]$table,[string]$schema,[string]$primary) {
    $cols = $schema.Split(' ')
    $tables[$table] = $cols
    $defs = foreach($col in $cols) {
        $label,$kind = $col.Split(':')
        $type = switch ($kind.TrimEnd('?')) {
            'i' { 'SHORT' }
            'l' { 'LONG' }
            'b' { 'OBJECT' }
            default { 'CHAR(' + $kind.TrimEnd('?').TrimStart('s') + ')' }
        }
        if(!$kind.EndsWith('?')) { $type += ' NOT NULL' }
        $label + ' ' + $type
    }
    $q=[char]96
    $defs=foreach($d in $defs){$a,$b=$d.Split(' ',2); "$q$a$q $b"}
    $keys=foreach($k in $primary.Split(',')){"$q$k$q"}
    Invoke-InstallerQuery ("CREATE TABLE $q$table$q ("+($defs -join ', ')+ ' PRIMARY KEY '+($keys -join ', ')+')')
}
function Add-InstallerRow([string]$table,[array]$data) {
    $cols = $tables[$table]
    if (!$cols -or $cols.Count -ne $data.Count) { throw "Wrong field count in $table" }
    $rec = $wi.CreateRecord([int]$data.Count)
    $names = @()
    $q=[char]96
    for($i=0;$i -lt $cols.Count;$i++) {
        $label,$kind = $cols[$i].Split(':')
        $names += "$q$label$q"
        if($null -eq $data[$i]) {continue}
        $j=$i+1
        switch($kind[0]) {
            'b' { $rec.SetStream($j,[string]$data[$i]) }
            's' { $rec.StringData($j)=[string]$data[$i] }
            default { $rec.IntegerData($j)=[int]$data[$i] }
        }
    }
    $marks = (@('?')*$data.Count) -join ','
    Invoke-InstallerQuery ("INSERT INTO $q$table$q (" + ($names -join ',') + ") VALUES ($marks)") $rec
}

Push-Location -LiteralPath $stage
try {
    $files=[ordered]@{
        Application=@('bin\MiniSkydive-Go.exe','MiniSky.exe|MiniSkydive-Go.exe')
        License=@('LICENSE','LICENSE')
        Notice=@('NOTICE','NOTICE')
        Upstream=@('UPSTREAM-LICENSE','UPSTREAM.TXT|UPSTREAM-LICENSE')
        ThirdParty=@('THIRD-PARTY-NOTICES.txt','THIRD.TXT|THIRD-PARTY-NOTICES.txt')
        ConfigExample=@('config.example.yaml','CONFIG.YML|config.example.yaml')
        Readme=@('README.md','README.md')
        Guide=@('docs\configuration.md','CONFIG.MD|configuration.md')
    }
    $built=$false
    $ddf=@('.OPTION EXPLICIT','.Set CabinetNameTemplate=payload.cab','.Set DiskDirectory1=.','.Set MaxDiskSize=0','.Set Cabinet=on','.Set Compress=on','.Set CompressionType=MSZIP')
    foreach($id in $files.Keys) {
        Copy-Item -LiteralPath (Join-Path $root $files[$id][0]) -Destination (Join-Path $stage $id)
        if ($id -eq 'Readme') {
            $text=[IO.File]::ReadAllText("$stage\Readme").Replace('docs/configuration.md','configuration.md')
            $text=$text -replace '\[[^\]]+\]\(docs/build\.md\) \u00b7 ', ''
            [IO.File]::WriteAllText("$stage\Readme",$text,[Text.UTF8Encoding]::new($false))
        }
        $ddf+=$id
    }
    Set-Content -LiteralPath '.\payload.ddf' -Value $ddf -Encoding ASCII
    & makecab.exe /F payload.ddf | Out-Null
    if ($LASTEXITCODE -ne 0 -or !(Test-Path -LiteralPath '.\payload.cab')) { throw 'MakeCab failed' }
    $file = Join-Path $stage 'installer.msi'
    $db = $wi.OpenDatabase([string]$file,3)
    $summary = $db.SummaryInformation(20)
    $summary.Property(1)=1252
    $summary.Property(2)='Installation Database'
    $summary.Property(3)="$name $release"
    $summary.Property(4)='MiniSkydive-Go contributors'
    $summary.Property(7)='x64;1033'
    $summary.Property(9)=[Guid]::NewGuid().ToString('B').ToUpperInvariant()
    $summary.Property(14)=500
    $summary.Property(15)=10
    $summary.Property(18)='MiniSkydive-Go MSI builder'
    $summary.Persist()
    New-InstallerTable Property 'Property:s72 Value:s0' Property
    $props=@{ProductName="$name $release";ProductCode=$product;ProductLanguage='1033';ProductVersion=$version;UpgradeCode=$upgrade;Manufacturer='MiniSkydive-Go contributors';ARPNOMODIFY=1;LIMITUI=1;ARPPRODUCTICON='App.ico';SecureCustomProperties='OLDERAPP;NEWERAPP';ARPCONTACT='MiniSkydive-Go contributors';ARPURLINFOABOUT='https://github.com/koazy0/MiniSkydive'}
    foreach($entry in $props.GetEnumerator()) {Add-InstallerRow Property @($entry.Key,$entry.Value)}
    New-InstallerTable Directory 'Directory:s72 Directory_Parent:s72? DefaultDir:s255' Directory
    Add-InstallerRow Directory @('TARGETDIR',$null,'SourceDir')
    foreach($id in @('LocalAppDataFolder','ProgramMenuFolder','DesktopFolder')) {Add-InstallerRow Directory @($id,'TARGETDIR','.')}
    Add-InstallerRow Directory @('APPS','LocalAppDataFolder','Programs')
    Add-InstallerRow Directory @('INSTALLDIR','APPS',"MiniSky|$name")
    New-InstallerTable Feature 'Feature:s38 Feature_Parent:s38? Title:s64? Description:s255? Display:i? Level:i Directory_:s72? Attributes:i' Feature
    Add-InstallerRow Feature @('Main',$null,$name,$null,1,1,'INSTALLDIR',8)
    New-InstallerTable Component 'Component:s72 ComponentId:s38? Directory_:s72 Attributes:i Condition:s255? KeyPath:s72?' Component
    Add-InstallerRow Component @('Assistant',$component,'INSTALLDIR',260,$null,'Marker')
    New-InstallerTable FeatureComponents 'Feature_:s38 Component_:s72' 'Feature_,Component_'
    Add-InstallerRow FeatureComponents @('Main','Assistant')
    New-InstallerTable Registry 'Registry:s72 Root:i Key:s255 Name:s255? Value:s0? Component_:s72' Registry
    Add-InstallerRow Registry @('Marker',1,"Software\$name\Installer",'Version',$release,'Assistant')
    New-InstallerTable File 'File:s72 Component_:s72 FileName:s255 FileSize:l Version:s72? Language:s20? Attributes:i? Sequence:i' File
    $seq=0
    foreach($id in $files.Keys) {
        $seq++
        $item=Get-Item -LiteralPath (Join-Path $stage $id)
        $fileVersion=$null
        if ($id -eq 'Application') { $fileVersion=(Get-Item -LiteralPath "$root\bin\MiniSkydive-Go.exe").VersionInfo.FileVersion }
        Add-InstallerRow File @($id,'Assistant',$files[$id][1],$item.Length,$fileVersion,$null,16384,$seq)
    }
    New-InstallerTable Media 'DiskId:i LastSequence:i DiskPrompt:s64? Cabinet:s255? VolumeLabel:s32? Source:s72?' DiskId
    Add-InstallerRow Media @(1,$seq,$null,'#payload.cab',$null,$null)
    $tables['_Streams']=@('Name:s62','Data:b')
    Add-InstallerRow '_Streams' @('payload.cab',"$stage\payload.cab")
    New-InstallerTable Icon 'Name:s72 Data:b' Name
    Add-InstallerRow Icon @('App.ico',"$root\build\windows\icon.ico")
    New-InstallerTable Shortcut 'Shortcut:s72 Directory_:s72 Name:s128 Component_:s72 Target:s72 Arguments:s255? Description:s255? Hotkey:i? Icon_:s72? IconIndex:i? ShowCmd:i? WkDir:s72?' Shortcut
    foreach($folder in @('DesktopFolder','ProgramMenuFolder')){
        Add-InstallerRow Shortcut @("Link$folder",$folder,"MiniSky|$name",'Assistant','[#Application]',$null,$name,$null,'App.ico',0,1,'INSTALLDIR')
    }
    New-InstallerTable Upgrade 'UpgradeCode:s38 VersionMin:s20? VersionMax:s20? Language:s255? Attributes:l Remove:s255? ActionProperty:s72' 'UpgradeCode,VersionMin,VersionMax,Language,Attributes'
    Add-InstallerRow Upgrade @($upgrade,$null,$version,$null,512,$null,'OLDERAPP')
    Add-InstallerRow Upgrade @($upgrade,$version,$null,$null,2,$null,'NEWERAPP')
    New-InstallerTable LaunchCondition 'Condition:s255 Description:s255' Condition
    Add-InstallerRow LaunchCondition @('Installed OR NOT NEWERAPP','A newer version is already installed.')
    $sequence=[ordered]@{FindRelatedProducts=25;LaunchConditions=100;CostInitialize=800;FileCost=900;CostFinalize=1000;InstallValidate=1400;InstallInitialize=1500;RemoveExistingProducts=1501;ProcessComponents=1600;UnpublishFeatures=1800;RemoveShortcuts=3200;RemoveRegistryValues=3300;RemoveFiles=3500;InstallFiles=4000;CreateShortcuts=4500;WriteRegistryValues=5000;RegisterUser=6000;RegisterProduct=6100;PublishFeatures=6300;PublishProduct=6400;InstallFinalize=6600}
    foreach ($table in @('InstallExecuteSequence','AdminExecuteSequence')) {
        New-InstallerTable $table 'Action:s72 Condition:s255? Sequence:i?' Action
        $actions=$sequence
        if ($table -eq 'AdminExecuteSequence') { $actions=[ordered]@{CostInitialize=800;FileCost=900;CostFinalize=1000;InstallValidate=1400;InstallInitialize=1500;InstallAdminPackage=3900;InstallFiles=4000;InstallFinalize=6600} }
        foreach($entry in $actions.GetEnumerator()) {
            $condition=$null
            if ($entry.Key -eq 'RemoveExistingProducts') { $condition='OLDERAPP AND NOT Installed' }
            Add-InstallerRow $table @($entry.Key,$condition,$entry.Value)
        }
    }
    $db.Commit()
    [GC]::Collect()
    [GC]::WaitForPendingFinalizers()
    [void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($summary)
    [void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($db)
    [void][Runtime.InteropServices.Marshal]::FinalReleaseComObject($wi)
    [GC]::Collect()
    [GC]::WaitForPendingFinalizers()
    Copy-Item -LiteralPath $file -Destination $target -Force
    $built = $true
    Write-Output "MSI $target"
    Write-Output "ProductCode $product"
} finally {
    Pop-Location
    # The staging directory was just created here. Leave it for diagnostics on error.
    if ($built -and (Test-Path -LiteralPath $target) -and ([IO.Path]::GetDirectoryName($stage) -eq $dest) -and ([IO.Path]::GetFileName($stage) -match '^\.msi-[0-9a-f]{32}$')) {
        Get-ChildItem -LiteralPath $stage -File | ForEach-Object { Remove-Item -LiteralPath $_.FullName -Force }
        Remove-Item -LiteralPath $stage
    }
}
