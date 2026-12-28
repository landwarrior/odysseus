// グラフのツールチップ。ブラウザ標準の title は見た目がブラウザごとに違うため、自前で出す。
// 値・名前・補足は data-tip-value / data-tip-label / data-tip-note から textContent で入れる（登録データを HTML として扱わない）。
// 折れ線は、ポインタの横位置に一番近い点を選び、縦の補助線を引く。
(function () {
  var tip = null;
  var active = null;

  function ensureTip() {
    if (tip) {
      return tip;
    }
    tip = document.createElement("div");
    tip.className = "chart-tip";
    tip.setAttribute("role", "tooltip");
    tip.hidden = true;
    var value = document.createElement("strong");
    value.className = "chart-tip-value";
    var row = document.createElement("span");
    row.className = "chart-tip-label";
    var key = document.createElement("span");
    key.className = "chart-tip-key";
    var label = document.createElement("span");
    row.appendChild(key);
    row.appendChild(label);
    tip.appendChild(value);
    tip.appendChild(row);
    var note = document.createElement("span");
    note.className = "chart-tip-note";
    tip.appendChild(note);
    document.body.appendChild(tip);
    return tip;
  }

  // place は tip を anchor（画面上の矩形）の上に置く。上に入らなければ下に置き、左右は画面内に収める。
  function place(anchor) {
    var margin = 8;
    var box = tip.getBoundingClientRect();
    var left = anchor.left + anchor.width / 2 - box.width / 2;
    left = Math.max(margin, Math.min(left, window.innerWidth - box.width - margin));
    var top = anchor.top - box.height - margin;
    if (top < margin) {
      top = anchor.bottom + margin;
    }
    tip.style.left = left + "px";
    tip.style.top = top + "px";
  }

  // markRect は mark のツールチップの基準にする矩形。点はその点、棒は値の端（棒の先）にする。
  function markRect(mark) {
    var dot = mark.querySelector(".dot");
    if (dot) {
      return dot.getBoundingClientRect();
    }
    var fill = mark.querySelector(".fill");
    if (!fill) {
      return mark.getBoundingClientRect();
    }
    var rect = fill.getBoundingClientRect();
    return { left: rect.right, right: rect.right, width: 0, top: rect.top, bottom: rect.bottom };
  }

  function show(mark, anchor) {
    var el = ensureTip();
    if (active && active !== mark) {
      active.classList.remove("is-active");
    }
    active = mark;
    mark.classList.add("is-active");
    el.querySelector(".chart-tip-value").textContent = mark.getAttribute("data-tip-value");
    el.querySelector(".chart-tip-label span:last-child").textContent = mark.getAttribute("data-tip-label");
    el.querySelector(".chart-tip-key").className = "chart-tip-key " + (mark.getAttribute("data-tip-series") || "");
    // 補足（差分など）は横棒だけにある。無いときは行ごと隠す。
    var note = el.querySelector(".chart-tip-note");
    note.textContent = mark.getAttribute("data-tip-note") || "";
    note.hidden = !note.textContent;
    el.hidden = false;
    moveCrosshair(mark);
    place(anchor || markRect(mark));
  }

  function hide() {
    if (tip) {
      tip.hidden = true;
    }
    if (active) {
      active.classList.remove("is-active");
      hideCrosshair(active);
      active = null;
    }
  }

  function crosshairOf(mark) {
    var plot = mark.closest(".plot");
    return plot ? plot.querySelector(".crosshair") : null;
  }

  function moveCrosshair(mark) {
    var line = crosshairOf(mark);
    var x = mark.getAttribute("data-x");
    if (!line || x === null) {
      return;
    }
    line.setAttribute("x1", x);
    line.setAttribute("x2", x);
    line.classList.add("is-active");
  }

  function hideCrosshair(mark) {
    var line = crosshairOf(mark);
    if (line) {
      line.classList.remove("is-active");
    }
  }

  // nearestPoint は plot の点のうち、clientX に横位置が一番近いものを返す。
  function nearestPoint(plot, clientX) {
    var best = null;
    var bestDistance = Infinity;
    plot.querySelectorAll(".point").forEach(function (point) {
      var rect = point.querySelector(".dot").getBoundingClientRect();
      var distance = Math.abs(rect.left + rect.width / 2 - clientX);
      if (distance < bestDistance) {
        best = point;
        bestDistance = distance;
      }
    });
    return best;
  }

  document.addEventListener("pointermove", function (event) {
    if (event.pointerType === "touch") {
      return;
    }
    var target = event.target;
    if (!(target instanceof Element)) {
      return;
    }
    var plot = target.closest(".line-chart .plot");
    if (plot) {
      var point = nearestPoint(plot, event.clientX);
      if (point && point !== active) {
        show(point);
      }
      return;
    }
    var bar = target.closest(".bar[data-tip-value]");
    if (bar) {
      if (bar !== active) {
        show(bar);
      }
      return;
    }
    if (active && document.activeElement !== active) {
      hide();
    }
  });

  // タッチでは pointermove が続かないので、触れた点や棒にそのまま出す。ほかを触れば消す。
  document.addEventListener("pointerdown", function (event) {
    if (event.pointerType !== "touch") {
      return;
    }
    var target = event.target instanceof Element ? event.target : null;
    var plot = target && target.closest(".line-chart .plot");
    var mark = plot ? nearestPoint(plot, event.clientX) : target && target.closest(".bar[data-tip-value]");
    if (mark) {
      show(mark);
    } else {
      hide();
    }
  });

  document.addEventListener("focusin", function (event) {
    var mark = event.target instanceof Element ? event.target.closest("[data-tip-value]") : null;
    if (mark) {
      show(mark);
    }
  });

  document.addEventListener("focusout", function (event) {
    if (event.target === active) {
      hide();
    }
  });

  document.addEventListener("keydown", function (event) {
    if (event.key === "Escape") {
      hide();
    }
  });

  // スクロールや幅の変更で位置がずれるので、出ていれば隠す。
  window.addEventListener("scroll", hide, { passive: true });
  window.addEventListener("resize", hide);
  document.documentElement.addEventListener("pointerleave", hide);
})();
