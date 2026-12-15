# HƯỚNG DẪN FLASH FIRMWARE R3P MINI SERVER OS (.BIN)

> Thiết bị: **Xiaomi Mi Router 3 Pro (mir3p / R3P)**
> Vi xử lý: **MediaTek MT7621AT @ 880MHz (Dual-core 4 threads, mipsle_24kc)**
> Bộ nhớ: **512MB DDR3 RAM + 256MB SLC NAND Flash**
> Phiên bản nền: **OpenWrt 25.12.5 (Linux Kernel 6.12.94)**
> Phiên bản dự án trong repo: **v1.1.38**. Ảnh factory/sysupgrade/miwifi trong thư mục này được build lại cho **v1.1.38 (2026-12-15)**; hai ảnh PB-Boot và Recovery vẫn là bản lịch sử **v1.0.0-rc1 (2026-11-06)**, chưa được rebuild.
>
> **CẢNH BÁO:** Flash firmware là thao tác rủi ro. Hãy xác nhận đúng model, đúng bootloader, kiểm tra SHA-256 trước khi flash và chuẩn bị đường cứu hộ (USB stock recovery / UART-TFTP). Các file v1.1.38 đã được build và ký OTA theo [`docs/RELEASE_SIGNING.md`](../../docs/RELEASE_SIGNING.md). Ảnh sysupgrade đã qua `sysupgrade -T` trên thiết bị thử nghiệm, nhưng **chưa được flash** lên thiết bị vận hành trong đợt cập nhật này.

---

## 1. Danh Sách File Firmware .bin

| Tên File .bin | Dung lượng | Mục Đích Sử Dụng | Cách Flash |
|---|---|---|---|
| **`openwrt-25.12.5-ramips-mt7621-xiaomi_mi-router-3-pro-squashfs-factory.bin`** | ~15.63 MB | Cài mới từ U-Boot gốc / PB-Boot (nếu đã xác nhận) / qua initramfs | **Không** flash file này từ giao diện **Breed Web UI** (xem Cách 3). Với U-Boot/PB-Boot, chỉ dùng khi quy trình tương ứng đã được xác nhận cho thiết bị. |
| **`openwrt-25.12.5-ramips-mt7621-xiaomi_mi-router-3-pro-squashfs-sysupgrade.bin`** | ~13.48 MB | Cập nhật hệ thống đang chạy OpenWrt / R3P OS | Chạy lệnh `sysupgrade` hoặc dùng Web UI (xem Cách 1). |
| **`R3P-Firmware-PB-Boot.bin`** | ~11.75 MB | Ảnh dành riêng cho bootloader **PB-Boot** (third-party); bản lịch sử v1.0.0-rc1 | Chỉ dùng khi thiết bị chắc chắn đang chạy PB-Boot. Không flash lên thiết bị còn U-Boot gốc/Breed. Xem cảnh báo ở Cách 2. |
| **`R3P-Recovery-Initramfs.bin`** | ~7.69 MB | Cứu hộ khẩn cấp, chạy hoàn toàn trên RAM, không ghi NAND; bản lịch sử v1.0.0-rc1 | Boot qua TFTP/Breed/PB-Boot rồi chạy `sysupgrade` từ OpenWrt RAM. |
| **`miwifi.bin`** | ~15.63 MB | **KHÔNG PHẢI firmware gốc Xiaomi.** File này trùng byte với ảnh factory OpenWrt v1.1.38 ở trên. | **Không dùng cho stock recovery.** Muốn về firmware gốc Xiaomi, tải firmware stock/developer chính hãng từ Xiaomi và tự đặt tên `miwifi.bin` trên USB (xem Cách 4). |

Nếu chỉ muốn nâng cấp hệ thống đang chạy, hãy dùng ảnh `sysupgrade` (Cách 1). Không dùng nhiều phương pháp trộn lẫn nếu chưa xác định được bootloader.

> Ảnh `R3P-Firmware-Sysupgrade.bin` ở thư mục gốc repo (artifact OTA qua GitHub) có cùng nội dung với ảnh sysupgrade v1.1.38 ở trên và đi kèm `.sha256` + `.sig`. Ảnh PB-Boot/Recovery cũ không có chữ ký v1.1.38.

---

## 2. Thông Số Đăng Nhập & Wi-Fi Mặc Định

Sau khi flash thành công, hệ thống thiết lập:
- **IP mặc định:** `192.168.2.1/24` (Web/API: `https://192.168.2.1:8443`; HTTP port 80 chuyển hướng sang HTTPS)
- **SSH:** `ssh root@192.168.2.1`
- **Tài khoản admin ban đầu:** `root` / `root`. **Chỉ dùng từ LAN/private.** API từ chối mật khẩu mặc định/yếu từ địa chỉ mạng công khai cho đến khi bạn đổi mật khẩu từ LAN. Hãy đổi ngay sau khi đăng nhập lần đầu (mật khẩu mới tối thiểu 12 ký tự). SSH root/root vẫn bật mặc định; hãy đổi mật khẩu root ngay và không mở SSH ra Internet.
- **Wi-Fi AP:** SSID 2.4GHz `r3pminisever`; **mật khẩu được tạo ngẫu nhiên riêng cho từng thiết bị** và áp dụng cho các AP interface (kể cả AP phụ nếu có). Vì không có PSK cố định, hãy kết nối router bằng cáp LAN cho lần cấu hình đầu, rồi lấy PSK và thông tin đăng nhập trong file `/root/r3p-first-boot-credentials.txt` (mode `0600`) qua SSH LAN. Lưu thông tin rồi xóa file đó.
- **SMB/NAS:** mặc định không có share, user hay guest SMB nào. Tạo share/user trong giao diện NAS sau khi đăng nhập.
- **API token:** được sinh tự động lần đầu tại `/etc/r3p/api-token` (và bản sao `/root/r3p-api-token`); không hiển thị trong log/API. Đổi mật khẩu root không làm mất token này. Không chụp/publish token.
- **Lưu ý:** Router mặc định chặn input WAN, nhưng nếu bạn tự mở port-forward (SSH/Web), hãy đổi mật khẩu trước hoặc dùng VPN. Tài liệu bảo mật chi tiết: [`docs/architecture/SECURITY_MODEL.md`](../../docs/architecture/SECURITY_MODEL.md).

---

## 3. Hướng Dẫn Chi Tiết Từng Phương Pháp Flash

### Cách 1: Nâng cấp trực tiếp từ OpenWrt / R3P OS (khuyên dùng)

1. Kết nối LAN, SSH vào router: `ssh root@192.168.2.1`.
2. (Nên làm) Sao lưu cấu hình trước khi flash:
   - Trong Web UI: **System → Backup** tải bản backup đã làm sạch (hoặc tạo encrypted backup nếu cần giữ toàn bộ bí mật).
   - Hoặc `sysupgrade -b /tmp/r3p-backup.tar.gz` rồi copy về máy.
3. Copy ảnh sysupgrade vào router:
   ```bash
   scp openwrt-25.12.5-ramips-mt7621-xiaomi_mi-router-3-pro-squashfs-sysupgrade.bin root@192.168.2.1:/tmp/sysupgrade.bin
   ```
4. Kiểm tra file trên router (SHA-256 phải khớp `sha256sums.txt`):
   ```bash
   ssh root@192.168.2.1 'sha256sum /tmp/sysupgrade.bin'
   ```
5. Flash. **`-n` sẽ xóa cấu hình hiện tại**; bỏ `-n` nếu muốn giữ cấu hình (chỉ làm khi chắc chắn tương thích):
   ```bash
   ssh root@192.168.2.1 'sysupgrade -v -n /tmp/sysupgrade.bin'
   ```
6. Router tự reboot. Đăng nhập lại ở địa chỉ trong Mục 2. Nếu không vào được sau khi reboot, dùng Cách 2/3 hoặc cứu hộ UART/TFTP.

> Nếu nâng cấp qua **Web UI → System → Firmware**, hãy kiểm tra lại cấu hình “keep settings” (tương ứng `-n` hay không) trước khi xác nhận.

---

### Cách 2: Flash qua PB-Boot (chỉ khi đã xác nhận thiết bị đang chạy PB-Boot)

> **Cảnh báo PB-Boot:** PB-Boot là bootloader bên thứ ba (PandoraBox). Cách ghi NAND và phân vùng có thể khác U-Boot gốc của Xiaomi/Breed. **Chỉ** dùng quy trình này khi bạn đã xác nhận thiết bị đang chạy PB-Boot; **không** flash `R3P-Firmware-PB-Boot.bin` lên máy còn U-Boot gốc hoặc Breed. Không làm theo hướng dẫn của Breed cho PB-Boot. Nếu không xác định được bootloader, hãy dùng Cách 1 (nếu OpenWrt đang chạy) hoặc phương pháp initramfs ở Cách 3 / cứu hộ UART.

1. Rút nguồn, giữ Reset, cắm nguồn và giữ khoảng 5–8 giây (đèn LED nhấp nháy) rồi thả.
2. Đặt IP tĩnh cho PC: `192.168.1.2/24`, gateway `192.168.1.1`.
3. Mở `http://192.168.1.1`.
4. Chọn file dành đúng cho PB-Boot: **`R3P-Firmware-PB-Boot.bin`**. Không dùng file `miwifi.bin` hay `R3P-Firmware-Sysupgrade.bin` ở bước này.
5. Flash và chờ hoàn tất; không rút nguồn giữa chừng. Kiểm tra lại version/kernel sau khi reboot (xem Readme phần Breed caveat nếu thiết bị từng bị flash chéo).

---

### Cách 3: Thiết bị đang chạy Breed — KHÔNG flash qua Breed Web UI

**Không flash ảnh OpenWrt (factory/sysupgrade) từ giao diện Web của Breed.** Breed nhận diện board là R3G; layout flash khác mir3p và có thể để lại UBI không boot được (boot loop). File `R3P-Firmware-Sysupgrade.bin` là tar archive và firmware stock Xiaomi cũng không phải ảnh mà Breed Web UI chấp nhận đúng cách.

Quy trình an toàn (tóm tắt; chi tiết và caveat trong [`Readme.md`](../../Readme.md) mục *Installing OpenWrt on a unit that already has the Breed bootloader*):

1. Tải `R3P-Recovery-Initramfs.bin` (hoặc ảnh `initramfs-kernel.bin` tương ứng) và ảnh `squashfs-sysupgrade.bin` của profile `xiaomi_mi-router-3-pro`; phục vụ chúng qua HTTP trên PC (ví dụ IP `192.168.1.10`). Đặt IP tĩnh cho PC trong dải `192.168.1.0/24`.
2. Vào Breed (giữ Reset khi cấp nguồn), telnet tới `192.168.1.1`, tải initramfs vào RAM và boot:
   ```sh
   wget http://192.168.1.10:8080/R3P-Recovery-Initramfs.bin
   boot mem 0x80001000
   ```
3. Khi OpenWrt đã chạy trên RAM, cắm cáp vào **cổng LAN** (không phải WAN), SSH `root@192.168.1.1` (không mật khẩu), copy ảnh sysupgrade vào `/tmp`, kiểm tra rồi flash:
   ```sh
   sysupgrade --test /tmp/openwrt-...-squashfs-sysupgrade.bin
   sysupgrade -n /tmp/openwrt-...-squashfs-sysupgrade.bin
   ```
4. Sau khi reboot, xác minh hệ thống chạy từ NAND (`mount` có ubifs trên `/overlay`) và kiểm tra `uname -r` khớp bản mới (Breed có thể autoboot kernel cũ — xem caveat trong Readme). Nếu không chắc kernel nào đang boot, đừng lặp lại mù quáng; kiểm tra kỹ trước khi flash tiếp.

---

### Cách 4: Khôi phục firmware gốc Xiaomi qua USB (miwifi.bin)

> **Không dùng file `miwifi.bin` đi kèm repo này** — nó là ảnh factory OpenWrt, không phải firmware Xiaomi. Bạn phải tải firmware stock/developer chính hãng Xiaomi từ nguồn của Xiaomi (xem link trong Readme) và tự đổi tên thành `miwifi.bin`.

1. Chuẩn bị USB FAT32 (khuyến nghị ≤ 32 GB), định dạng MBR.
2. Copy firmware Xiaomi gốc đã đổi tên `miwifi.bin` vào thư mục gốc của USB.
3. Cắm USB vào cổng USB 3.0 của router, rút nguồn.
4. Giữ nút Reset, cắm nguồn, tiếp tục giữ đến khi đèn LED nhấp nháy vàng (khoảng 10–12 giây) rồi thả.
5. Router đọc `miwifi.bin` và nạp lại firmware. Quá trình mất 3–5 phút; đèn xanh lam là hoàn tất.

> Cách này chỉ áp dụng khi bootloader/U-Boot gốc và phân vùng `kernel_stock` còn nguyên. Nếu đã ghi đè `kernel_stock` hoặc thiết bị đang ở Breed/PB-Boot, xem Readme/deployment/recovery/RECOVERY_PLAN.md để chọn đúng phương pháp cứu hộ.

---

## 4. Kiểm Tra Mã Băm SHA256

Trước khi flash, kiểm tra toàn vẹn file:
```powershell
Get-FileHash -Algorithm SHA256 releases\firmware-bin\*.bin
```
So sánh với nội dung `sha256sums.txt` (hoặc file `.sha256` tương ứng). Không flash nếu hash không khớp.

Từ **v1.1.37**, các cập nhật GitHub OTA (bundle/binary/sysupgrade) yêu cầu chữ ký Ed25519 (`.sig`) và sysupgrade còn yêu cầu `.sha256`; xem [`docs/RELEASE_SIGNING.md`](../../docs/RELEASE_SIGNING.md). Hướng dẫn này dành cho flash thủ công; file tải lên thủ công qua trang admin là do admin tin cậy, không yêu cầu chữ ký nhưng vẫn phải đúng định dạng và an toàn.

---

## 5. Ghi Chú An Toàn

- Không tắt nguồn trong khi đang ghi NAND.
- Luôn giữ bản sao `factory.bin` / `bdata.bin` của đúng thiết bị ở nơi an toàn; không công khai chúng.
- Sau khi flash, kiểm tra: IP/SSH/HTTPS, `sysupgrade -T` (nếu còn OpenWrt), phiên bản trong `/etc/r3p/version.json`, đăng nhập mặc định đã bị thay hay chưa, Wi-Fi PSK lấy từ file first-boot, và các cổng WAN không mở ngoài ý muốn.
- Với firmware v1.1.38, kiểm tra thêm chữ ký artifacts và xác nhận đúng khóa công khai trước khi phát hành/OTA.
