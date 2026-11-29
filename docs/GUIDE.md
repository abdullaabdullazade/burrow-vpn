# Burrow, step by step

This guide assumes you have never rented a server or built an app before. Follow it top to bottom and you'll end up with your own VPN on your phone and computer.

**Contents**

1. [How the pieces fit](#1-how-the-pieces-fit)
2. [Rent a server](#2-rent-a-server)
3. [Connect to the server](#3-connect-to-the-server)
4. [Pick an address for your server](#4-pick-an-address-for-your-server)
5. [Install Burrow on the server](#5-install-burrow-on-the-server)
6. [Get your 16-digit login code](#6-get-your-16-digit-login-code)
7. [Build the apps](#7-build-the-apps)
   - [Android (APK)](#71-android-apk)
   - [Linux computer](#72-linux-computer)
   - [Windows computer](#73-windows-computer)
8. [Install and connect](#8-install-and-connect)
9. [Adding family and friends](#9-adding-family-and-friends)
10. [Something doesn't work](#10-something-doesnt-work)

---

## 1. How the pieces fit

There are three things:

| Thing | What it is | Who does it |
|---|---|---|
| **Server** | A computer in a data centre that your traffic goes through. | You set it up once (sections 2–6). |
| **Apps** | The Burrow app for phone and computer. Your server's address is **built into** the app. | **One person** builds them once (section 7). |
| **Login code** | A 16-digit number, like a password. | You create one per person (section 6). |

> **The important bit:** only the person who owns the server has to build the apps. After that, they send the APK or installer file to anyone they want to share with. Everyone else just installs the file and types in their code, with no technical steps at all.

You'll need roughly:

- **30 minutes** for the server
- **1–2 hours** for the first app build (mostly waiting while it compiles)
- **~€4–6 a month** for the server

---

## 2. Rent a server

Rent a small "VPS" (virtual private server) from any provider. Hetzner, Contabo, DigitalOcean, Vultr and Linode all work. Pick:

| Setting | Choose |
|---|---|
| Operating system | **Ubuntu 24.04** (22.04 also works) |
| Size | The cheapest plan is fine: 1 CPU, 1–2 GB RAM |
| Location | A country where the sites you need aren't blocked, as close to you as possible (faster) |
| Login | Password is fine. An SSH key is better if you know how. |

When it's ready, the provider shows you two things. Write them down:

- the server's **IP address**, four numbers like `203.0.113.10`
- the **root password** (or your SSH key)

### Open the ports

Many providers (Hetzner, DigitalOcean, Vultr, AWS…) have a **firewall in their web panel**. If yours does, allow these incoming ports:

| Port | Type | Used for |
|---|---|---|
| 22 | TCP | Logging in to the server (SSH) |
| 80 | TCP | Getting a free HTTPS certificate |
| 443 | TCP | The app logging in |
| 51820 | UDP | VPN tunnel |
| 51900 | UDP | VPN tunnel, disguised (this is the one that gets through blocks) |

If the panel has no firewall section, you can skip this. The installer opens the ports on the server itself.

---

## 3. Connect to the server

You type commands on the server through a "terminal".

**Windows:** press <kbd>Win</kbd>, type `PowerShell`, open it.
**macOS:** open **Terminal** (Applications → Utilities).
**Linux:** open your terminal app.

Then type the following, using your server's IP instead of the example:

```bash
ssh root@203.0.113.10
```

- The first time, it asks `Are you sure you want to continue connecting?` Type `yes` and press Enter.
- Type the root password. **Nothing appears while you type**, which is normal. Press Enter.

When you see something like `root@ubuntu:~#`, you're in. Every command in sections 5 and 6 is typed here.

> If your provider gave you a user like `ubuntu` instead of `root`, log in with `ssh ubuntu@203.0.113.10` and then type `sudo -i` to become root.

---

## 4. Pick an address for your server

The app talks to your server over HTTPS, which needs a name (a "hostname"), not just an IP.

**No domain? Use a free one.** [sslip.io](https://sslip.io) turns any IP into a name automatically. Take your IP, replace the dots with dashes and add a word in front:

| Your IP | Your hostname |
|---|---|
| `203.0.113.10` | `vpn.203-0-113-10.sslip.io` |
| `198.51.100.7` | `vpn.198-51-100-7.sslip.io` |

It works immediately with no sign-up. To make it harder to guess, use a random word instead of `vpn`, e.g. `x7k2.203-0-113-10.sslip.io`.

**Have your own domain?** In your domain's DNS settings, add an **A record** such as `vpn.yourdomain.com` pointing to the server IP. Wait a few minutes before continuing.

From now on, **"your hostname"** means this name.

---

## 5. Install Burrow on the server

In the server terminal (section 3), run these three commands one by one. Replace `vpn.203-0-113-10.sslip.io` with **your hostname**:

```bash
apt update && apt install -y git
git clone https://github.com/abdullaabdullazade/burrow-vpn.git
cd burrow-vpn/selfhost/deploy && API_HOST=vpn.203-0-113-10.sslip.io ./install.sh
```

The installer takes 3–5 minutes. It:

1. installs WireGuard (the VPN), Shadowsocks (the disguise), a DNS server and nginx (the web server)
2. builds the small Burrow API
3. gets a free HTTPS certificate from Let's Encrypt
4. opens the right ports

When it finishes you'll see:

```
Done. Create an account:  burrow-admin add 30
Build the apps with:      BURROW_API_HOST=vpn.203-0-113-10.sslip.io BURROW_API_IP=203.0.113.10
```

**Copy that last line somewhere safe.** You need it in section 7.

**Optional: show the right country and city in the app.** By default the app shows "Unknown". To set a location, run the install command like this instead. Re-running it is safe, but connected devices drop for a few seconds:

```bash
API_HOST=vpn.203-0-113-10.sslip.io COUNTRY=Germany CITY=Frankfurt LOC_CODE=de-fra LAT=50.11 LON=8.68 ./install.sh
```

**Check it worked.** Open this in your browser (with your hostname):

```
https://vpn.203-0-113-10.sslip.io/app/v1/api-addrs
```

If you see something like `["203.0.113.10:443"]`, the server is ready.

---

## 6. Get your 16-digit login code

Still on the server:

```bash
burrow-admin add 365
```

It prints something like:

```
1234567890123456 expires 2027-11-29T18:20:02Z
```

That number is the **login code** for one person. `365` is how many days it's valid. One code works on up to **5 devices**.

| Task | Command |
|---|---|
| See all codes and their devices | `burrow-admin list` |
| Add 30 more days to a code | `burrow-admin extend 1234567890123456 30` |
| Delete a code (disconnects its devices) | `burrow-admin delete 1234567890123456` |

Treat codes like passwords. Anyone who has one can use your server.

---

## 7. Build the apps

The apps must be built **with your server's address inside them**. That's what the two values from section 5 are for:

```
BURROW_API_HOST=vpn.203-0-113-10.sslip.io
BURROW_API_IP=203.0.113.10
```

Only one person needs to do this. After that, share the files (section 9).

> **Easiest machine to build on: a Linux computer** (Ubuntu or Fedora). If you only have Windows, install Ubuntu inside it with WSL: open PowerShell **as administrator**, run `wsl --install`, restart, open "Ubuntu" from the Start menu, and follow the Linux steps there. The Android app can't be built directly on Windows, but it can be built inside WSL.

### Get the code

On the computer you'll build on, open a terminal and run:

```bash
git clone https://github.com/abdullaabdullazade/burrow-vpn.git
cd burrow-vpn
```

> No `git`? Ubuntu: `sudo apt install git`. Fedora: `sudo dnf install git`. Windows: install [Git for Windows](https://git-scm.com/download/win).

Every build command below is run from this `burrow-vpn` folder.

### Install Rust (needed for every app)

```bash
curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh -s -- -y
source "$HOME/.cargo/env"
```

On Windows (not WSL), download and run `rustup-init.exe` from [rustup.rs](https://rustup.rs) instead.

---

### 7.1 Android (APK)

**Takes about 1 hour the first time.** Needs ~25 GB of free disk space.

**Step 1: system packages**

```bash
# Ubuntu / Debian / WSL
sudo apt install -y protobuf-compiler libprotobuf-dev gcc openjdk-21-jdk unzip
# Fedora
sudo dnf install -y protobuf-compiler protobuf-devel gcc java-21-openjdk-devel unzip
```

**Step 2: Rust for Android**

```bash
./scripts/setup-rust android
```

**Step 3: Android SDK and NDK.** Either install [Android Studio](https://developer.android.com/studio) and add **NDK (Side by side) 27.3.13750724** in *Settings → Languages & Frameworks → Android SDK → SDK Tools* (tick *Show Package Details*), or install the command-line tools only:

```bash
mkdir -p ~/Android/Sdk/cmdline-tools && cd ~/Android/Sdk/cmdline-tools
curl -LO https://dl.google.com/android/repository/commandlinetools-linux-13114758_latest.zip
unzip -q commandlinetools-linux-*_latest.zip && mv cmdline-tools latest && cd -
export ANDROID_HOME=~/Android/Sdk
yes | $ANDROID_HOME/cmdline-tools/latest/bin/sdkmanager --licenses
$ANDROID_HOME/cmdline-tools/latest/bin/sdkmanager "platform-tools" "ndk;27.3.13750724"
echo "sdk.dir=$ANDROID_HOME" > android/local.properties
```

> The `commandlinetools-…zip` file name changes over time. If the download fails, get the current link from the "Command line tools only" section of the [Android Studio download page](https://developer.android.com/studio#command-line-tools-only).

**Step 4: build.** Use your own two values from section 5:

```bash
export BURROW_API_HOST=vpn.203-0-113-10.sslip.io
export BURROW_API_IP=203.0.113.10
cd android && ./gradlew assembleOssProdDebug
```

When it prints `BUILD SUCCESSFUL`, your APK is at:

```
android/app/build/outputs/apk/ossProd/debug/app-oss-prod-debug.apk
```

Rename it to something friendly like `burrow.apk`.

---

### 7.2 Linux computer

**Takes 20–40 minutes the first time.**

**Step 1: system packages**

```bash
# Ubuntu / Debian
sudo apt install -y gcc libdbus-1-dev protobuf-compiler libprotobuf-dev libmnl-dev libnftnl-dev rpm nodejs npm
# Fedora
sudo dnf install -y gcc dbus-devel protobuf-compiler protobuf-devel libmnl-devel libnftnl-devel rpm-build nodejs npm
```

The app needs Node.js 22 or newer (`node --version`). If your distribution ships an older one, install it from [nodejs.org](https://nodejs.org) or with [volta](https://volta.sh).

**Step 2: Rust for Linux**

```bash
./scripts/setup-rust linux
```

**Step 3: build.** Use your own two values:

```bash
export BURROW_API_HOST=vpn.203-0-113-10.sslip.io
export BURROW_API_IP=203.0.113.10
./build.sh --optimize --disable-update-notification
```

The installers land in the `dist/` folder:

- `BurrowVPN-…_x86_64.rpm` for Fedora, RHEL and openSUSE
- `BurrowVPN-…_amd64.deb` for Ubuntu, Debian and Mint

---

### 7.3 Windows computer

> ⚠️ The Windows build follows Mullvad's upstream build process with the same two variables. We haven't tested it end to end yet. If you try it, please [open an issue](https://github.com/abdullaabdullazade/burrow-vpn/issues) and tell us how it went.

**Step 1: install these, in this order**

1. [Git for Windows](https://git-scm.com/download/win). This also gives you **Git Bash**, which you'll use for the build.
2. [Visual Studio Build Tools 2022](https://visualstudio.microsoft.com/downloads/#build-tools-for-visual-studio-2022). In the installer, tick **"Desktop development with C++"**.
3. [Rust](https://rustup.rs): run `rustup-init.exe` and accept the defaults.
4. [Node.js](https://nodejs.org) 22 or newer (LTS).
5. [protoc](https://github.com/protocolbuffers/protobuf/releases): download `protoc-…-win64.zip`, unzip it to `C:\protoc`, and add `C:\protoc\bin` to your PATH (Start → "Edit the system environment variables" → Environment Variables → Path → New).

**Step 2: build.** Open **Git Bash**, then:

```bash
git clone https://github.com/abdullaabdullazade/burrow-vpn.git
cd burrow-vpn
./scripts/setup-rust windows
rustup target add i686-pc-windows-msvc
export BURROW_API_HOST=vpn.203-0-113-10.sslip.io
export BURROW_API_IP=203.0.113.10
./build.sh --optimize
```

The installer `BurrowVPN-….exe` ends up in `dist/`. Windows will warn that it's from an unknown publisher, because it isn't code-signed. Click **More info → Run anyway**.

---

## 8. Install and connect

> **Using the official Mullvad app on the same computer?** Uninstall it first. Both apps control the same system firewall, so they can't run together. (On Android they can live side by side.)

### Android

1. Copy `burrow.apk` to the phone (USB, Telegram "Saved Messages", Google Drive…).
2. Tap it. Android asks to allow installing from this source. Allow it.
3. Open **Burrow VPN**, type your **16-digit code**, tap **Log in**.
4. Tap **Connect** and accept the VPN permission prompt.

### Linux

```bash
# Fedora (the --allowerasing flag removes the official Mullvad app if it's installed)
sudo dnf install ./BurrowVPN-*_x86_64.rpm --allowerasing
# Ubuntu / Debian
sudo apt install ./BurrowVPN-*_amd64.deb
```

Open **Burrow VPN** from your app menu, log in with your code and press **Connect**.

### Windows

Run `BurrowVPN-….exe`, open **Burrow VPN** from the Start menu, log in and press **Connect**.

### Is it working?

When connected, the app shows **"Connected"** in green with your server's country. To double-check, open [ifconfig.me](https://ifconfig.me) in a browser: it should show your **server's IP**, not your own.

---

## 9. Adding family and friends

You don't need to build anything again.

1. On the server: `burrow-admin add 365` gives you a new code.
2. Send them the **APK / installer file** you built, plus **their code**.
3. They install, type the code and connect.

Each code allows 5 devices. To cut someone off, run `burrow-admin delete <their code>`.

---

## 10. Something doesn't work

| What you see | Likely cause | Fix |
|---|---|---|
| Installer stops at the **certbot** step | Port 80 is closed, or your hostname doesn't point at the server | Open port 80 in your provider's firewall (section 2). For your own domain, check the A record. Then run the install command again. |
| App says **"Invalid account number"** | Typo, or the code was deleted | Run `burrow-admin list` on the server and check the code. |
| App stuck on **"Connecting…"** | UDP ports 51820/51900 blocked in the provider's firewall | Open both UDP ports (section 2). |
| Connected, but **websites don't load** | DNS or forwarding problem on the server | On the server run `systemctl status burrow-dns burrow-ss wg-quick@wg-burrow`. All three should say `active (running)`. |
| App says **"Blocking internet"** after a failed connect | That's the kill switch protecting you | Tap **Disconnect** and the normal internet comes back. |
| Build error mentioning **`protoc`** or `google/protobuf/…proto` | The protobuf "dev" package is missing | Install `libprotobuf-dev` (Ubuntu) or `protobuf-devel` (Fedora). |
| Build error **"BURROW_API_IP is not a valid IPv4 address"** | Typo in the IP | It must be four numbers with dots, e.g. `203.0.113.10`. |
| The app connects to the wrong server or shows "vpn.example.com" | Built without the two variables | Run the two `export` lines in the **same terminal** right before building, then build again. |

Still stuck? [Open an issue](https://github.com/abdullaabdullazade/burrow-vpn/issues) with what you ran and the exact error. Remove your IP and codes before posting.
