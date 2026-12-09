-- Perinci deskripsi bawaan sambil menjaga deskripsi yang telah diedit perangkat desa.
WITH defaults(id, old_description, new_description) AS (
    VALUES
        ('lt-sku',
         'Untuk menerangkan kegiatan usaha Anda di Desa Simpur.',
         'Gunakan surat ini jika Anda menjalankan usaha di Desa Simpur dan perlu menerangkan kegiatan usaha tersebut untuk keperluan administrasi. Pada formulir, isi nama, jenis, dan lokasi usaha.'),
        ('lt-sktm',
         'Untuk menerangkan kondisi ekonomi keluarga saat mengurus bantuan atau layanan.',
         'Gunakan surat ini untuk menerangkan kondisi ekonomi keluarga saat mengurus bantuan atau layanan yang meminta SKTM. Pada formulir, isi jumlah tanggungan dan pilih kategori penghasilan bulanan.'),
        ('lt-skd',
         'Untuk menerangkan tempat tinggal di Desa Simpur.',
         'Gunakan surat ini untuk menerangkan tempat tinggal Anda di Desa Simpur, baik menetap maupun sementara. Pada formulir, cantumkan wilayah RW dan lama tinggal.'),
        ('lt-spn',
         'Untuk melengkapi berkas pendaftaran nikah di KUA.',
         'Gunakan surat ini untuk melengkapi berkas sebelum mendaftarkan pernikahan di KUA. Pada formulir, cantumkan nama calon pasangan, status perkawinan sebelumnya, dan KUA tujuan.')
)
UPDATE letter_types
SET description = defaults.new_description,
    updated_at = strftime('%Y-%m-%dT%H:%M:%SZ', 'now')
FROM defaults
WHERE letter_types.id = defaults.id
  AND letter_types.description = defaults.old_description;
