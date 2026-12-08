(function () {
  "use strict";

  // 1. Quick-fill akun demo pada halaman login (aktif saat DEMO_MODE=true)
  document.querySelectorAll("[data-demo-email]").forEach(function (btn) {
    btn.addEventListener("click", function () {
      var emailInput = document.getElementById("loginEmail");
      var passInput = document.getElementById("loginPassword");
      if (emailInput) emailInput.value = btn.getAttribute("data-demo-email") || "";
      if (passInput) passInput.value = btn.getAttribute("data-demo-password") || "";
      if (emailInput) emailInput.focus();
    });
  });

  // 2. Toggle lihat/sembunyikan kata sandi
  document.querySelectorAll("[data-toggle-password]").forEach(function (btn) {
    btn.addEventListener("click", function () {
      var targetId = btn.getAttribute("data-toggle-password");
      var inp = document.getElementById(targetId);
      if (!inp) return;
      var show = inp.type === "password";
      inp.type = show ? "text" : "password";
      btn.textContent = show ? "Sembunyikan" : "Lihat";
    });
  });

  // 3. Validasi cepat ukuran/ekstensi file di client (tetap divalidasi ulang magic bytes di server!)
  document.querySelectorAll('input[type="file"][data-max-bytes]').forEach(function (inp) {
    inp.addEventListener("change", function () {
      var maxBytes = parseInt(inp.getAttribute("data-max-bytes") || "5242880", 10);
      var hint = document.getElementById(inp.id + "_hint");
      var file = inp.files && inp.files[0];
      if (!file) return;
      var ext = (file.name.split(".").pop() || "").toLowerCase();
      var allowed = ["pdf", "jpg", "jpeg", "png"];
      if (allowed.indexOf(ext) === -1) {
        if (hint) {
          hint.textContent = "Format tidak didukung. Pilih file PDF, JPG, atau PNG.";
          hint.className = "field-error";
        }
        inp.value = "";
        return;
      }
      if (file.size > maxBytes) {
        if (hint) {
          hint.textContent = "Ukuran file melebihi batas maksimal " + Math.round(maxBytes / (1024 * 1024)) + " MB.";
          hint.className = "field-error";
        }
        inp.value = "";
        return;
      }
      if (hint) {
        var kb = Math.max(1, Math.round(file.size / 1024));
        hint.textContent = "Siap diunggah: " + file.name + " (" + kb + " KB)";
        hint.className = "field-hint";
      }
    });
  });

  // 4. Dialog konfirmasi sebelum kirim form (FR-18 & aksi kritis admin) + anti double-submit
  var backdrop = document.getElementById("confirmModal");
  var titleEl = document.getElementById("confirmModalTitle");
  var msgEl = document.getElementById("confirmModalMsg");
  var okBtn = document.getElementById("confirmModalOk");
  var cancelBtn = document.getElementById("confirmModalCancel");
  var pendingForm = null;
  var pendingSubmitter = null;

  function closeModal() {
    if (!backdrop) return;
    backdrop.classList.remove("open");
    backdrop.setAttribute("aria-hidden", "true");
    pendingForm = null;
    pendingSubmitter = null;
  }

  if (cancelBtn) cancelBtn.addEventListener("click", closeModal);
  if (backdrop) {
    backdrop.addEventListener("click", function (e) {
      if (e.target === backdrop) closeModal();
    });
  }
  document.addEventListener("keydown", function (e) {
    if (e.key === "Escape" && backdrop && backdrop.classList.contains("open")) {
      closeModal();
    }
  });

  if (okBtn) {
    okBtn.addEventListener("click", function () {
      if (!pendingForm) return;
      var form = pendingForm;
      var submitter = pendingSubmitter;
      form.dataset.confirmed = "1";
      closeModal();
      disableSubmitButtons(form);
      if (submitter && submitter.name) {
        var hidden = document.createElement("input");
        hidden.type = "hidden";
        hidden.name = submitter.name;
        hidden.value = submitter.value;
        form.appendChild(hidden);
      }
      form.submit();
    });
  }

  function disableSubmitButtons(form) {
    form.querySelectorAll('button[type="submit"]').forEach(function (b) {
      b.disabled = true;
    });
  }

  document.querySelectorAll("form[data-confirm]").forEach(function (form) {
    form.addEventListener("submit", function (e) {
      if (form.dataset.confirmed === "1") {
        disableSubmitButtons(form);
        return;
      }
      if (!form.checkValidity()) {
        return; // Biarkan validasi native browser menampilkan pesan dulu
      }
      if (!backdrop) return;
      e.preventDefault();
      var submitter = e.submitter || null;
      var msg = (submitter && submitter.getAttribute("data-confirm")) || form.getAttribute("data-confirm");
      var title = (submitter && submitter.getAttribute("data-confirm-title")) || form.getAttribute("data-confirm-title") || "Konfirmasi Tindakan";
      if (titleEl) titleEl.textContent = title;
      if (msgEl) msgEl.textContent = msg;
      pendingForm = form;
      pendingSubmitter = submitter;
      backdrop.classList.add("open");
      backdrop.setAttribute("aria-hidden", "false");
      if (okBtn) okBtn.focus();
    });
  });

  // 5. Switcher jenis surat pada formulir pengajuan baru
  var ltSwitch = document.getElementById("letterTypeSwitch");
  if (ltSwitch) {
    ltSwitch.addEventListener("change", function () {
      var code = encodeURIComponent(ltSwitch.value || "SKU");
      window.location.href = "/pengajuan/" + code;
    });
  }
})();
