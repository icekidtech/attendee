@echo off
REM Database setup script for local development (Windows)

setlocal enabledelayedexpansion

echo Setting up local PostgreSQL database...

REM Load environment variables from .env file
for /f "tokens=1,2 delims==" %%A in (.env) do (
    if not "%%A"=="" (
        if not "%%A:~0,1%%"=="#" (
            set "%%A=%%B"
        )
    )
)

REM Use defaults if not set
if not defined DB_HOST set DB_HOST=localhost
if not defined DB_PORT set DB_PORT=5432
if not defined DB_USER set DB_USER=postgres
if not defined DB_PASSWORD set DB_PASSWORD=postgres
if not defined DB_NAME set DB_NAME=attendee

echo Database configuration:
echo   Host: !DB_HOST!
echo   Port: !DB_PORT!
echo   User: !DB_USER!
echo   Name: !DB_NAME!

REM Check if psql is available
where psql >nul 2>nul
if errorlevel 1 (
    echo Error: psql is not installed. Please install PostgreSQL.
    exit /b 1
)

echo.
echo Creating database '!DB_NAME!'...
set PGPASSWORD=!DB_PASSWORD!
psql -h !DB_HOST! -U !DB_USER! -tc "SELECT 1 FROM pg_database WHERE datname = '!DB_NAME!'" | find "1" >nul
if errorlevel 1 (
    psql -h !DB_HOST! -U !DB_USER! -c "CREATE DATABASE !DB_NAME!;"
)

echo Database '!DB_NAME!' is ready.
echo.
echo Next steps:
echo   1. Run migrations: make migrate-up
echo   2. Start the server: make run
