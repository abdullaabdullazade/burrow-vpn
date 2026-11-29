# Your own VPN in 7 steps

No tech skills needed. You copy and paste a few lines, and every screenshot below is from a real run on a fresh Ubuntu server.

**What you get:** your own VPN for your phone and computer. It also works on networks that block normal VPNs.

**What you need:**

- about **€5 a month** for a small server
- about **30 minutes**
- a computer (Windows, Mac or Linux) to set it up

> **Only one person does the setup.** If a friend or family member already runs Burrow, skip to **[step 7](#step-7-install-the-app-and-connect)**: ask them for the app file and a login code, and you're done in two minutes.

---

## Step 1. Rent a server

A server is a computer in a data centre. Your internet traffic will go through it.

Go to any hosting company (**Hetzner**, **Contabo**, **DigitalOcean**, **Vultr**…), create an account and order the **cheapest** server ("VPS") with:

| Option | Pick this |
|---|---|
| System / image | **Ubuntu 24.04** |
| Size | the cheapest one is enough |
| Location | a country where the sites you need are open, close to you for speed |

When it's ready, the website shows you two things. **Write them down:**

- **IP address**: four numbers with dots, like `203.0.113.10`
- **root password**

**Firewall:** if the website has a **Firewall** page for your server, allow these ports. If it doesn't have one, skip this.

| Port | Type |
|---|---|
| 22, 80, 443 | TCP |
| 51820, 51900 | UDP |

---

## Step 2. Log in to your server

You control the server by typing commands in a **terminal** window.

- **Windows:** press the <kbd>Windows</kbd> key, type **PowerShell**, press Enter.
- **Mac:** open **Terminal** (in Applications → Utilities).
- **Linux:** open **Terminal**.

Type this, using **your** IP address, and press Enter:

```
ssh root@203.0.113.10
```

- If it asks *"Are you sure you want to continue connecting?"*, type **`yes`** and press Enter.
- Type your **password** and press Enter. **You won't see anything while you type.** That's normal.

![Logging in to the server over SSH](images/guide-1-ssh.png)

When you see `root@…:~#`, you're inside your server. ✅

---

## Step 3. Give your server a name

Apps need a **name** for your server, not just numbers. There's a free trick for this: take your IP address, change the **dots** into **dashes**, and add `vpn.` in front and `.sslip.io` at the end.

| If your IP is | your server's name is |
|---|---|
| `203.0.113.10` | `vpn.203-0-113-10.sslip.io` |
| `198.51.100.7` | `vpn.198-51-100-7.sslip.io` |

That's it. Nothing to register or sign up for. We'll call this **your server name**.

---

## Step 4. Install Burrow on the server

Copy these lines into the terminal **one at a time**, pressing Enter after each. In the last one, put **your server name** in place of `vpn.203-0-113-10.sslip.io`.

```
apt update && apt install -y git
```

```
git clone https://github.com/abdullaabdullazade/burrow-vpn.git
```

```
cd burrow-vpn/selfhost/deploy && API_HOST=vpn.203-0-113-10.sslip.io ./install.sh
```

Wait **3–5 minutes**. Lots of text scrolls by. When it ends like this, it worked:

![The installer finishing with "Done"](images/guide-2-install.png)

📝 **Copy the yellow line** (`BURROW_API_HOST=… BURROW_API_IP=…`) and keep it somewhere safe. The apps are built with it.

**Check it from your browser.** Open `https://` + your server name + `/app/v1/api-addrs`:

![The check page in a browser](images/guide-4-check.png)

If you see your IP like this, the server is ready. ✅

---

## Step 5. Make a login code

Still in the terminal, type:

```
burrow-admin add 365
```

![Creating a 16-digit login code](images/guide-3-code.png)

The **16-digit number** is a login code, like a password for the VPN. `365` means it works for 365 days.

- One code works on **5 devices** (for example your phone, laptop and tablet).
- Make a **separate code for each person**, so you can switch someone off without affecting the others.
- Keep codes private. Anyone with a code can use your server.

| To… | type |
|---|---|
| see all codes | `burrow-admin list` |
| add 30 days to a code | `burrow-admin extend 1234567890123456 30` |
| delete a code | `burrow-admin delete 1234567890123456` |

---

## Step 6. Get the apps

The app has your server's address **built in**, so it has to be made once for your server. This is the only technical part, and **only the person who set up the server does it**. Everyone else just gets the finished file.

You need the yellow line from step 4. Then build the apps for the devices you use, following the steps below:

<details>
<summary><b>📱 Android app (APK)</b> — about 1 hour, on a Linux computer</summary>

On Windows, install Ubuntu inside it first: open PowerShell **as administrator**, run `wsl --install`, restart, and open **Ubuntu** from the Start menu. Then do the following in that Ubuntu window.

**1. Get the code and the tools**

```bash
sudo apt install -y git protobuf-compiler libprotobuf-dev gcc openjdk-21-jdk unzip curl
git clone https://github.com/abdullaabdullazade/burrow-vpn.git
cd burrow-vpn
curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh -s -- -y
source "$HOME/.cargo/env"
./scripts/setup-rust android
```

On Fedora, use `sudo dnf install -y git protobuf-compiler protobuf-devel gcc java-21-openjdk-devel unzip curl` for the first line.

**2. Android tools**

```bash
mkdir -p ~/Android/Sdk/cmdline-tools && cd ~/Android/Sdk/cmdline-tools
curl -LO https://dl.google.com/android/repository/commandlinetools-linux-13114758_latest.zip
unzip -q commandlinetools-linux-*_latest.zip && mv cmdline-tools latest && cd -
export ANDROID_HOME=~/Android/Sdk
yes | $ANDROID_HOME/cmdline-tools/latest/bin/sdkmanager --licenses
$ANDROID_HOME/cmdline-tools/latest/bin/sdkmanager "platform-tools" "ndk;27.3.13750724"
echo "sdk.dir=$ANDROID_HOME" > android/local.properties
```

**3. Build.** Paste **your** yellow line from step 4, with `export` in front of each part:

```bash
export BURROW_API_HOST=vpn.203-0-113-10.sslip.io
export BURROW_API_IP=203.0.113.10
cd android && ./gradlew assembleOssProdDebug
```

When it says `BUILD SUCCESSFUL`, the app is at `android/app/build/outputs/apk/ossProd/debug/app-oss-prod-debug.apk`. Rename it to **`burrow.apk`**.

</details>

<details>
<summary><b>🐧 Linux app</b> — about 30 minutes</summary>

```bash
# Ubuntu / Debian
sudo apt install -y git gcc libdbus-1-dev protobuf-compiler libprotobuf-dev libmnl-dev libnftnl-dev rpm nodejs npm curl
# Fedora (use this line instead of the one above)
sudo dnf install -y git gcc dbus-devel protobuf-compiler protobuf-devel libmnl-devel libnftnl-devel rpm-build nodejs npm curl

git clone https://github.com/abdullaabdullazade/burrow-vpn.git
cd burrow-vpn
curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh -s -- -y
source "$HOME/.cargo/env"
./scripts/setup-rust linux

export BURROW_API_HOST=vpn.203-0-113-10.sslip.io
export BURROW_API_IP=203.0.113.10
./build.sh --optimize --disable-update-notification
```

The installers are in the `dist/` folder: `.rpm` for Fedora and `.deb` for Ubuntu/Debian. Node.js must be version 22 or newer (`node --version`). If it's older, get it from [nodejs.org](https://nodejs.org).

</details>

<details>
<summary><b>🪟 Windows app</b></summary>

> ✅ Built, installed and connected end to end on Windows 11 (x64). The first build takes 20–40 minutes; later builds are much faster.

**1. Install the tools.** Open **PowerShell as administrator** (right-click → *Run as administrator*) and run:

```powershell
winget install -e --id Git.Git
winget install -e --id Rustlang.Rustup
winget install -e --id OpenJS.NodeJS.LTS
winget install -e --id Google.Protobuf
winget install -e --id Microsoft.VisualStudio.2022.BuildTools --override "--wait --passive --add Microsoft.VisualStudio.Workload.VCTools --includeRecommended"
```

The last one takes 10–20 minutes (it can sit on the *Win11SDK* package for a while, that's normal). When everything is done, **restart the computer**. If you skip the restart, `protoc` and `cargo` won't be on `PATH` yet and the build stops with *protoc not found*.

**2. Build.** Open **Git Bash** from the Start menu and run (use your own two values):

```bash
git config --global core.longpaths true
git clone --recurse-submodules https://github.com/abdullaabdullazade/burrow-vpn.git
cd burrow-vpn
./scripts/setup-rust windows
export BURROW_API_HOST=vpn.203-0-113-10.sslip.io
export BURROW_API_IP=203.0.113.10
./build.sh --optimize
```

The installer `.exe` ends up in `dist/`.

**3. Coming from the official Mullvad app?** The installer replaces it, but its old settings stay behind (chosen country, WireGuard port, multihop). Burrow then can't find a matching server and shows *"The selected WireGuard port is not supported"*. Fix it once, in Git Bash or PowerShell:

```bash
"/c/Program Files/Burrow VPN/resources/mullvad.exe" reset-settings
```

This keeps you logged in and switches back to Burrow's defaults (any server, Shadowsocks).

</details>

---

## Step 7. Install the app and connect

### On a phone (Android)

1. Send `burrow.apk` to your phone (USB cable, Telegram, Google Drive… anything works).
2. Tap the file. Android asks to allow installing apps from this source. Tap **Allow**.
3. Open **Burrow VPN**, type your **16-digit code**, tap **Log in**.
4. Tap **Connect**, then **OK** on the VPN question.

| Log in | Logged in | Allow the VPN | Connected ✅ |
|:---:|:---:|:---:|:---:|
| ![](images/phone-1-login.png) | ![](images/phone-2-disconnected.png) | ![](images/phone-3-permission.png) | ![](images/phone-4-connected.png) |

### On a computer

**Linux:** double-click the downloaded file, or install it from a terminal:

```bash
sudo dnf install ./BurrowVPN-*.rpm      # Fedora
sudo apt install ./BurrowVPN-*.deb      # Ubuntu / Debian
```

**Windows:** run the `.exe` installer.

Then open **Burrow VPN**, type your code, press **Login**, then **Connect**.

| Log in | Logged in | Connected ✅ |
|:---:|:---:|:---:|
| ![](images/desktop-1-login.png) | ![](images/desktop-2-disconnected.png) | ![](images/desktop-3-connected.png) |

> **Have the official Mullvad app on the same computer?** Remove it first. The two can't run side by side on a computer (on Android they can).

### Is it really working?

When it says **CONNECTED** in green, open [ipinfo.io/ip](https://ipinfo.io/ip) in your browser. It should show **your server's IP**, not your home one.

---

## Sharing with family and friends

No new build is needed.

1. Make them a code: `burrow-admin add 365`
2. Send them the **app file** (`burrow.apk` or the installer) **and their code**.
3. They do step 7. Done.

To switch someone off: `burrow-admin delete <their code>`.

---

## Something's wrong?

| You see | What to do |
|---|---|
| The installer stops at **certbot** | Port **80** is closed. Open it in your hosting company's firewall (step 1), then run the last command of step 4 again. |
| **"Invalid account number"** | Check the code for typos. `burrow-admin list` shows all valid codes. |
| Stuck on **"Connecting…"** | UDP ports **51820** and **51900** are closed. Open them in the hosting company's firewall (step 1). |
| **CONNECTED**, but websites don't open | On the server, run `systemctl restart wg-quick@wg-burrow burrow-dns burrow-ss burrow-api`. |
| **"Blocking internet"** | That's the safety switch: it blocks traffic until the VPN works. Tap **Disconnect** to get normal internet back. |
| **"Too many devices"** | A code allows 5 devices. In the app, go to the account page (👤) and remove an old device. |
| The app shows **vpn.example.com** or never logs in | It was built without the yellow line. Run the two `export` lines in the **same window** right before building. |

Still stuck? [Open an issue](https://github.com/abdullaabdullazade/burrow-vpn/issues) and paste the exact error. **Don't include your IP or codes.**
