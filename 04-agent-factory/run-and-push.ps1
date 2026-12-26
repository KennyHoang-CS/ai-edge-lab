# Run-and-Push Script - AI Software Factory End-to-End Workflow
# Orchestrates the Docker container execution and GitHub PR delivery.

# 1. Ensure ./workspace and ./reports exist on the host
$workspacePath = Join-Path -Path (Get-Location) -ChildPath "workspace"
$reportsPath = Join-Path -Path (Get-Location) -ChildPath "reports"

New-Item -ItemType Directory -Force -Path $workspacePath, $reportsPath | Out-Null

Write-Host "Workspace: $workspacePath" -ForegroundColor White
Write-Host "Reports:   $reportsPath" -ForegroundColor White

# 2. Run the Docker container with real NVIDIA API calls
Write-Host "Starting Docker container..." -ForegroundColor Cyan

$dockerArgs = @(
    "run", "--rm", "--init",
    "--user", "factoryuser",
    "--memory=4g",
    "--memory-swap=4g",
    "--cpus=2",
    "--pids-limit=256",
    "--cap-drop=ALL",
    "--security-opt", "no-new-privileges",
    "-e", "NVIDIA_API_KEY",
    "-e", "NVIDIA_MODEL",
    "-e", "PYTHONUNBUFFERED=1",
    "-v", "factory-hermes-config:/home/factoryuser/.hermes",
    "-v", "${workspacePath}:/app/workspace",
    "-v", "${reportsPath}:/app/reports",
    "ai-agent-factory",
    "python3", "factory.py", "event-dedup"
)

& docker @dockerArgs
$exitCode = $LASTEXITCODE

Write-Host "Docker exit code: $exitCode" -ForegroundColor White

# 3. Abort immediately if docker run exits with non-zero status
if ($exitCode -ne 0) {
    Write-Host "ERROR: Docker container failed with exit code $exitCode" -ForegroundColor Red
    exit 1
}

Write-Host "Docker container completed successfully." -ForegroundColor Green

# 4. Write STAGE_4_COMPLETED.md in the project root
$timestamp = Get-Date -Format "yyyyMMdd-HHMMss"
$stageFile = Join-Path -Path (Get-Location) -ChildPath "STAGE_4_COMPLETED.md"
$stageContent = "Stage 4: exercise completed successfully`nTimestamp: $timestamp"
$stageContent | Out-File -FilePath $stageFile -Encoding utf8
Write-Host "Created: $stageFile" -ForegroundColor White

# 5. Remove any nested .git directories inside ./workspace
$workspaceGitDirs = Get-ChildItem -Path $workspacePath -Recurse -Force -Directory -Filter ".git" -ErrorAction SilentlyContinue
foreach ($gitDir in $workspaceGitDirs) {
    Write-Host "Removing nested .git directory: $($gitDir.FullName)" -ForegroundColor Yellow
    Remove-Item -Path $gitDir.FullName -Recurse -Force -ErrorAction SilentlyContinue
}

# 6. Create a new branch and commit full project + generated outputs
$branchName = "stage-4-event-dedup-$timestamp"
Write-Host "Creating branch: $branchName" -ForegroundColor Cyan
git checkout -B $branchName

Write-Host "Staging files..." -ForegroundColor Cyan
git add .

Write-Host "Committing changes..." -ForegroundColor Cyan
git commit -m "Stage 4: exercise completed successfully (event-dedup)"

Write-Host "Pushing to origin..." -ForegroundColor Cyan
git push -u origin $branchName

# 7. Open Pull Request via gh pr create (with fallback)
$ghAvailable = Get-Command gh -ErrorAction SilentlyContinue
$ghAuthenticated = $false

if ($ghAvailable) {
    & gh auth status 2>&1 | Out-Null
    if ($LASTEXITCODE -eq 0) {
        $ghAuthenticated = $true
    }
}

if ($ghAuthenticated) {
    Write-Host "Opening Pull Request via gh pr create..." -ForegroundColor Cyan
    $prBody = @"
This PR contains the completed Stage 4 exercise with:
- Isolated run workspaces with timestamped directories
- Real NVIDIA API code review (no mocks)
- Full pipeline execution: Hermes -> OpenCode -> Testing -> NVIDIA review
- STAGE_4_COMPLETED.md marker file
- Generated code and reports in workspace/ and reports/
"@
    & gh pr create --title "Stage 4: exercise completed successfully (event-dedup)" --body $prBody
} else {
    Write-Host "gh not authenticated - create your PR manually or run: gh pr create --fill" -ForegroundColor Yellow
}

Write-Host "`n=== Stage 4 Workflow Complete ===" -ForegroundColor Green
Write-Host "Branch:  $branchName" -ForegroundColor Cyan
Write-Host "Reports: $reportsPath" -ForegroundColor Cyan
