#!/usr/bin/env bash
set -euo pipefail

PKG="imu-studio"
VER="0.3.1"
REV="1"
ARCH="arm64"

echo "[1/5] Running tests..."
go test -race ./...

echo "[2/5] Ensuring screenshots and 256x256 icon exist..."
go run ./cmd/shots -out assets/screenshots -icon assets/images/imu-studio-icon.png

echo "[3/5] Cross-compiling ${ARCH} static binary (CGO_ENABLED=0)..."
mkdir -p dist
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -ldflags="-s -w" -o "dist/${PKG}" ./cmd/imu-studio

echo "[4/5] Staging Debian package (zero /etc/, zero postinst, non-root)..."
STAGE="$(mktemp -d)"
trap 'rm -rf "$STAGE"' EXIT

mkdir -p "${STAGE}/DEBIAN"
mkdir -p "${STAGE}/usr/share/APPLaunch/bin"
mkdir -p "${STAGE}/usr/share/APPLaunch/applications"
mkdir -p "${STAGE}/usr/share/APPLaunch/share/images"

install -m 0755 "dist/${PKG}" "${STAGE}/usr/share/APPLaunch/bin/${PKG}"
install -m 0644 "assets/images/imu-studio-icon.png" "${STAGE}/usr/share/APPLaunch/share/images/imu-studio-icon.png"

cat << 'EOF' > "${STAGE}/usr/share/APPLaunch/applications/imu-studio.desktop"
[Desktop Entry]
Type=Application
Name=IMU Studio
Comment=9-DoF Cube, Tap X-Ray, BCG/Tremor, 3D Magic Wand, Shaper, FFT & 6-Model ML
Exec=/usr/share/APPLaunch/bin/imu-studio
Icon=/usr/share/APPLaunch/share/images/imu-studio-icon.png
Terminal=false
Sysplause=true
Categories=Utility;System;
EOF
chmod 0644 "${STAGE}/usr/share/APPLaunch/applications/imu-studio.desktop"

cat << EOF > "${STAGE}/DEBIAN/control"
Package: ${PKG}
Version: ${VER}-${REV}
Section: utils
Priority: optional
Architecture: ${ARCH}
Maintainer: Zhenya <61760187+igenexxx@users.noreply.github.com>
Description: CardputerZero 9-DoF Inertial Engineering, Vibration FFT & 6-Model IMU ML Lab (Pure Go)
 Non-root BMI270 + BMM150 Linux IIO studio (v0.3.1) featuring Smart AutoBaselineWarmup,
 8 Guided 3-Step Quick Missions (including Wall/Tank Tap X-Ray & 3D Air Magic Wand),
 Madgwick Quaternion AHRS Horizon, 2D Bubble Level & 3D Wireframe Cube, Hard/Soft-Iron
 Magnetic Metal/Tracker Finder, 100 Hz Vibration FFT & ISO 10816 Grade A-F, Tilt-Compensated
 3D Compass, Dual-Axis Klipper/K1C Input Shaper (X+Y printer.cfg & read-only Moonraker
 status), STA/LTA Silent Tamper Guard, 5s-pre/10s-post RAM Black-Box PreTriggerRing &
 In-App Replay Viewer, Software Gait Pedometer, G-Force Traction Circle, Machine Baseline
 Drift, Secret Knock Matcher, Dual-Modal Wall/Material Tap X-Ray (IMUTapNet-1D + BMM150),
 Contactless BCG Pulse/Breathing + Soldering Tremor + Keystroke Side-Channel Demo
 (IMUBioNet-1D, non-medical), 3D Air-Writing Magic Wand (IMUGestureNet-1D + custom spells),
 6-model INT8 .czml Neural Suite (Domains 17-22, ~48 KB), StudioEventBus, sandboxed CSV
 export, and opt-in 30-tool MCP.
EOF

echo "[5/5] Building dist/${PKG}_${VER}-${REV}_${ARCH}.deb..."
dpkg-deb --root-owner-group --build "${STAGE}" "dist/${PKG}_${VER}-${REV}_${ARCH}.deb"
ls -lh "dist/${PKG}_${VER}-${REV}_${ARCH}.deb"
