(function () {
  "use strict";

  // 1. Quick-fill akun pada halaman login (aktif saat DEMO_MODE=true)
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

  // 3. Validasi cepat ukuran/ekstensi file di client (tetap divalidasi ulang magic bytes di server)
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

  // 4. Dialog peringatan validasi kustom (menggantikan tooltip bawaan browser)
  var alertBackdrop = document.getElementById("alertModal");
  var alertTitleEl = document.getElementById("alertModalTitle");
  var alertMsgEl = document.getElementById("alertModalMsg");
  var alertOkBtn = document.getElementById("alertModalOk");
  var focusAfterAlert = null;

  function reducedMotion() {
    return window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  }

  function invalidContainer(el) {
    return el.closest(".check-row") || el.closest(".field") || el;
  }

  function markInvalid(form, el) {
    form.querySelectorAll(".is-invalid").forEach(function (node) {
      node.classList.remove("is-invalid");
    });
    if (!el) return;
    var box = invalidContainer(el);
    box.classList.add("is-invalid");
    var clear = function () {
      box.classList.remove("is-invalid");
    };
    el.addEventListener("input", clear, { once: true });
    el.addEventListener("change", clear, { once: true });
  }

  function openAlert(title, message, targetEl) {
    if (!alertBackdrop) return false;
    if (alertTitleEl) alertTitleEl.textContent = title || "Periksa kembali formulir";
    if (alertMsgEl) alertMsgEl.textContent = message || "Lengkapi bagian yang diperlukan sebelum melanjutkan.";
    focusAfterAlert = targetEl || null;
    alertBackdrop.classList.add("open");
    alertBackdrop.setAttribute("aria-hidden", "false");
    if (alertOkBtn) alertOkBtn.focus();
    return true;
  }

  function closeAlert() {
    if (!alertBackdrop) return;
    alertBackdrop.classList.remove("open");
    alertBackdrop.setAttribute("aria-hidden", "true");
    var el = focusAfterAlert;
    focusAfterAlert = null;
    if (el && typeof el.focus === "function") {
      try {
        el.scrollIntoView({ behavior: reducedMotion() ? "auto" : "smooth", block: "center" });
      } catch (_) {}
      el.focus();
    }
  }

  if (alertOkBtn) alertOkBtn.addEventListener("click", closeAlert);
  if (alertBackdrop) {
    alertBackdrop.addEventListener("click", function (e) {
      if (e.target === alertBackdrop) closeAlert();
    });
  }

  function labelForField(el) {
    if (el.id) {
      var lbl = document.querySelector('label[for="' + el.id.replace(/"/g, '\\"') + '"]');
      if (lbl) {
        return lbl.textContent.replace(/\*/g, "").replace(/\s+/g, " ").trim();
      }
    }
    var parentLabel = el.closest("label");
    if (parentLabel) {
      return parentLabel.textContent.replace(/\*/g, "").replace(/\s+/g, " ").trim();
    }
    return "ini";
  }

  function describeValidity(el) {
    var customTitle = el.getAttribute("data-validation-title");
    var customMsg = el.getAttribute("data-validation-msg");
    if (customMsg) {
      return {
        title: customTitle || "Periksa kembali formulir",
        message: customMsg
      };
    }

    var v = el.validity;
    var label = labelForField(el);
    if (el.type === "checkbox" && v.valueMissing) {
      return {
        title: "Konfirmasi diperlukan",
        message: "Centang kotak persetujuan terlebih dahulu sebelum melanjutkan."
      };
    }
    if (el.type === "file" && v.valueMissing) {
      return {
        title: "Berkas belum dipilih",
        message: "Unggah berkas " + label + " (PDF, JPG, atau PNG) terlebih dahulu."
      };
    }
    if (el.tagName === "SELECT" && v.valueMissing) {
      return {
        title: "Pilihan belum ditentukan",
        message: "Pilih salah satu opsi pada " + label + " sebelum melanjutkan."
      };
    }
    if (v.valueMissing) {
      var col = label === "ini" ? "Kolom ini" : "Kolom " + label;
      return {
        title: "Data belum lengkap",
        message: col + " wajib diisi sebelum melanjutkan."
      };
    }
    if (el.type === "email" && v.typeMismatch) {
      return {
        title: "Format email belum sesuai",
        message: "Masukkan alamat email yang valid, misalnya nama@contoh.id."
      };
    }
    if (v.tooShort) {
      return {
        title: "Isian terlalu pendek",
        message: label + " minimal terdiri dari " + el.minLength + " karakter."
      };
    }
    if (v.rangeUnderflow || v.rangeOverflow || v.badInput) {
      return {
        title: "Nilai tidak valid",
        message: "Masukkan angka yang sesuai pada " + label + "."
      };
    }
    return {
      title: "Periksa kembali formulir",
      message: "Pastikan isian pada " + label + " sudah benar sebelum melanjutkan."
    };
  }

  // 5. Dialog konfirmasi sebelum kirim form + anti double-submit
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
    if (e.key !== "Escape") return;
    if (alertBackdrop && alertBackdrop.classList.contains("open")) {
      closeAlert();
    } else if (backdrop && backdrop.classList.contains("open")) {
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

  document.querySelectorAll("form").forEach(function (form) {
    var needsValidation = Boolean(
      form.querySelector("[required], [minlength], [type='email']") ||
      form.querySelector("[data-require-field]")
    );
    var needsConfirm = form.hasAttribute("data-confirm");
    if (!needsValidation && !needsConfirm) return;

    // Nonaktifkan tooltip bawaan browser secara progresif (tetap aktif jika JS mati).
    if (needsValidation && alertBackdrop) {
      form.noValidate = true;
    }

    var lastClickedSubmit = null;
    form.querySelectorAll('button[type="submit"]').forEach(function (btn) {
      btn.addEventListener("click", function () {
        lastClickedSubmit = btn;
      });
    });

    form.addEventListener("submit", function (e) {
      if (form.dataset.confirmed === "1") {
        disableSubmitButtons(form);
        return;
      }

      var submitter = e.submitter || lastClickedSubmit;

      // Cek field wajib khusus tombol tertentu (mis. catatan wajib saat Minta Perbaikan).
      if (submitter && submitter.hasAttribute("data-require-field")) {
        var reqId = submitter.getAttribute("data-require-field");
        var reqEl = document.getElementById(reqId);
        if (reqEl && !reqEl.value.trim()) {
          e.preventDefault();
          markInvalid(form, reqEl);
          openAlert(
            submitter.getAttribute("data-require-title") || "Catatan wajib diisi",
            submitter.getAttribute("data-require-msg") || "Lengkapi catatan terlebih dahulu sebelum melanjutkan.",
            reqEl
          );
          return;
        }
      }

      if (needsValidation && !form.checkValidity()) {
        var firstInvalid = form.querySelector(":invalid");
        if (firstInvalid && alertBackdrop) {
          e.preventDefault();
          markInvalid(form, firstInvalid);
          var info = describeValidity(firstInvalid);
          openAlert(info.title, info.message, firstInvalid);
          return;
        }
      }

      if (!needsConfirm || !backdrop) return;
      e.preventDefault();
      var msg = (submitter && submitter.getAttribute("data-confirm")) || form.getAttribute("data-confirm");
      var title = (submitter && submitter.getAttribute("data-confirm-title")) || form.getAttribute("data-confirm-title") || "Konfirmasi Tindakan";
      var okLabel = (submitter && submitter.getAttribute("data-confirm-ok")) || form.getAttribute("data-confirm-ok") || "Ya, Lanjutkan";
      if (titleEl) titleEl.textContent = title;
      if (msgEl) msgEl.textContent = msg;
      if (okBtn) okBtn.textContent = okLabel;
      pendingForm = form;
      pendingSubmitter = submitter;
      backdrop.classList.add("open");
      backdrop.setAttribute("aria-hidden", "false");
      if (okBtn) okBtn.focus();
    });
  });

  // 6. Switcher jenis surat pada formulir pengajuan baru
  var ltSwitch = document.getElementById("letterTypeSwitch");
  if (ltSwitch) {
    ltSwitch.addEventListener("change", function () {
      var code = encodeURIComponent(ltSwitch.value || "SKU");
      window.location.href = "/pengajuan/" + code;
    });
  }
})();
