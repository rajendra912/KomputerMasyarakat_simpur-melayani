-- Perbarui deskripsi bawaan yang masih sama persis dengan data awal.
WITH defaults(id, old_description, new_description) AS (
    VALUES
        ('lt-sku',
         'Layanan pengajuan surat keterangan yang berkaitan dengan kegiatan usaha masyarakat di Desa Simpur. Diprioritaskan berdasarkan hasil wawancara perangkat desa.',
         'Untuk menerangkan kegiatan usaha Anda di Desa Simpur.'),
        ('lt-sktm',
         'Usulan layanan tambahan (simulasi) untuk pengajuan surat keterangan kondisi ekonomi warga sesuai ketentuan pemerintah desa.',
         'Untuk menerangkan kondisi ekonomi keluarga saat mengurus bantuan atau layanan.'),
        ('lt-skd',
         'Usulan layanan tambahan (simulasi) untuk pengajuan surat keterangan tempat tinggal tetap maupun sementara di wilayah Desa Simpur.',
         'Untuk menerangkan tempat tinggal di Desa Simpur.'),
        ('lt-spn',
         'Usulan layanan tambahan (simulasi) untuk pengajuan berkas pengantar administrasi pernikahan sebelum dilanjutkan ke KUA Kecamatan Belik.',
         'Untuk melengkapi berkas pendaftaran nikah di KUA.')
)
UPDATE letter_types
SET description = defaults.new_description,
    updated_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
FROM defaults
WHERE letter_types.id = defaults.id
  AND letter_types.description = defaults.old_description;
