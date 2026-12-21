# Qerjoo

Aplikasi desktop Windows untuk mencatat jam kerja per workspace, lengkap dengan project, Kanban, to-do, dan pekerjaan adhoc. Ditulis dengan Go dan [Gio](https://gioui.org).

## Fitur

- **Clock-in dengan durasi.** Pilih lama bekerja atau jam selesai. Aplikasi mengingatkan sebelum waktunya habis, lalu terkunci sampai Anda clock-out atau menambah jam.
- **Project dengan milestone.** Persentase naik hanya saat milestone ditandai selesai, sesuai bobotnya.
- **Project berjalan.** Tanpa milestone, untuk maintenance rutin. Fitur baru, bug, dan permintaan lain masuk ke Kanban sebagai kartu berjenis.
- **Kanban, to-do, dan adhoc.** Waktu tiap tugas tercatat selama sesi berjalan.
- **Rekap mingguan dan bulanan** per workspace.
- **Timer mini** yang tetap terlihat di atas jendela lain.

Data disimpan di komputer sendiri, di `%APPDATA%\Qerjoo\data.db`. Variabel `QERJOO_DIR` mengganti folder itu, misalnya untuk pengujian.

## Membangun

Skrip build berjalan di WSL atau Linux dengan Go di `~/.local/go/bin`.

```bash
bash gio/build.sh          # build/bin/Qerjoo.exe
bash gio/instal/build.sh   # aplikasi dan pemasang, build/bin/Qerjoo-Setup.exe
```

Dari Git Bash di Windows, awali dengan `w.sh` supaya skrip dijalankan di WSL: `bash w.sh gio/instal/build.sh`.

## Menguji

```bash
bash w.sh test.sh    # aturan jam kerja dan data
bash gio/test.sh     # semua layar, tanpa membuka jendela
```

## Susunan folder

| Folder | Isi |
|---|---|
| `core/` | Aturan sesi, data, dan rekap |
| `gio/` | Aplikasi native |
| `gio/instal/` | Pemasang dan penghapus |
| `main.go`, `frontend/`, `cmd/web/` | Versi lama dengan WebView2 |

## Keterbatasan

- Gio tidak mendukung pembaca layar di Windows.
- Versi native dan versi lama memakai data yang sama. Jangan membuka keduanya bersamaan.

Font Figtree memakai lisensi SIL Open Font License, lihat `gio/Figtree-OFL.txt`.
