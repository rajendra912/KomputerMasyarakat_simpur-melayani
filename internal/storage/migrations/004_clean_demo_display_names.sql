-- Rapikan nama tampilan akun & pemohon bawaan yang masih memakai label default awal.
UPDATE users
SET full_name = 'Warga 01',
    area_note = 'RW 01'
WHERE id = 'usr-warga-1'
  AND full_name = 'Warga Simulasi 01 (Siti Contoh)';

UPDATE users
SET full_name = 'Warga 02',
    area_note = 'RW 03'
WHERE id = 'usr-warga-2'
  AND full_name = 'Warga Simulasi 02 (Budi Contoh)';

UPDATE users
SET full_name = 'Admin',
    area_note = 'Kasi Pelayanan'
WHERE id = 'usr-admin-1'
  AND full_name = 'Perangkat Desa (Admin Demo)';

UPDATE applications
SET applicant_name = 'Warga 01',
    form_data_json = replace(form_data_json, 'Warga Simulasi 01 (Siti Contoh)', 'Warga 01')
WHERE applicant_name = 'Warga Simulasi 01 (Siti Contoh)';

UPDATE applications
SET applicant_name = 'Warga 02',
    form_data_json = replace(
        replace(form_data_json, 'Warga Simulasi 02 (Budi Contoh)', 'Warga 02'),
        'Warga Simulasi 05 (Ani Contoh)',
        'Warga 05'
    )
WHERE applicant_name = 'Warga Simulasi 02 (Budi Contoh)';
