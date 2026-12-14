// 日付（YYYY-MM-DD）と年月（YYYY-MM）の入力欄に付けるカレンダーです。
// ブラウザ標準の type="date" / "month" は表示がブラウザの言語に固定されるため、画面の言語（html の lang）で出すために自作しています。
// 対象は input[data-picker="date"] と input[data-picker="month"] です。あとから足した行でも動くよう、document で受けます。
// 月名と曜日は Intl で lang から作り、ボタンの文言は body の data-picker-* 属性から読みます。
(function () {
  "use strict";

  var lang = document.documentElement.getAttribute("lang") || "ja";
  var data = document.body ? document.body.dataset : {};
  var text = {
    dialog: data.pickerDialog || "",
    monthDialog: data.pickerMonthDialog || "",
    prevMonth: data.pickerPrevMonth || "<",
    nextMonth: data.pickerNextMonth || ">",
    prevYear: data.pickerPrevYear || "<<",
    nextYear: data.pickerNextYear || ">>",
    today: data.pickerToday || "",
    thisMonth: data.pickerThisMonth || "",
    clear: data.pickerClear || "",
    close: data.pickerClose || "",
    open: data.pickerOpen || ""
  };

  function formatter(options) {
    try {
      return new Intl.DateTimeFormat(lang, options);
    } catch (e) {
      return new Intl.DateTimeFormat(undefined, options);
    }
  }
  var titleFormat = formatter({ year: "numeric", month: "long" });
  var yearFormat = formatter({ year: "numeric" });
  var monthFormat = formatter({ month: "short" });
  var weekdayFormat = formatter({ weekday: "short" });
  var longDateFormat = formatter({ year: "numeric", month: "long", day: "numeric", weekday: "long" });

  var popup = null;
  var state = null; // { input, kind, year, month, day }  month は 0〜11

  function pad(n) {
    return (n < 10 ? "0" : "") + n;
  }

  function daysIn(year, month) {
    return new Date(year, month + 1, 0).getDate();
  }

  // parse は kind（date / month）として value を読み、{ year, month, day } を返します。読めなければ null です。
  // 2026/4/1、2026.4.1、20260401 のような書き方も受けます。
  function parse(kind, value) {
    var s = String(value || "").trim().replace(/[\/.]/g, "-");
    if (/^\d{8}$/.test(s) && kind === "date") {
      s = s.slice(0, 4) + "-" + s.slice(4, 6) + "-" + s.slice(6);
    } else if (/^\d{6}$/.test(s) && kind === "month") {
      s = s.slice(0, 4) + "-" + s.slice(4);
    }
    var m = kind === "date" ? /^(\d{4})-(\d{1,2})-(\d{1,2})$/.exec(s) : /^(\d{4})-(\d{1,2})$/.exec(s);
    if (!m) {
      return null;
    }
    var year = Number(m[1]);
    var month = Number(m[2]) - 1;
    var day = kind === "date" ? Number(m[3]) : 1;
    if (month < 0 || month > 11 || day < 1 || day > daysIn(year, month)) {
      return null;
    }
    return { year: year, month: month, day: day };
  }

  function format(kind, year, month, day) {
    var ym = year + "-" + pad(month + 1);
    return kind === "date" ? ym + "-" + pad(day) : ym;
  }

  function isPickerInput(el) {
    return el && el.matches && el.matches("input[data-picker]");
  }

  function kindOf(input) {
    return input.getAttribute("data-picker") === "month" ? "month" : "date";
  }

  // prepare は input に、カレンダーを開けることを支援技術へ伝える属性を付けます。
  function prepare(input) {
    if (input.hasAttribute("aria-haspopup")) {
      return;
    }
    input.setAttribute("aria-haspopup", "dialog");
    input.setAttribute("aria-expanded", "false");
    if (text.open && !input.hasAttribute("title")) {
      input.setAttribute("title", text.open);
    }
  }

  function el(tag, className, content) {
    var node = document.createElement(tag);
    if (className) {
      node.className = className;
    }
    if (content !== undefined) {
      node.textContent = content;
    }
    return node;
  }

  function navButton(label, symbol, onClick) {
    var b = el("button", "picker-nav", symbol);
    b.type = "button";
    b.setAttribute("aria-label", label);
    b.title = label;
    b.addEventListener("click", onClick);
    return b;
  }

  function actionButton(label, onClick) {
    var b = el("button", "picker-action", label);
    b.type = "button";
    b.addEventListener("click", onClick);
    return b;
  }

  function open(input, focusGrid) {
    if (state && state.input === input) {
      if (focusGrid) {
        focusCurrent();
      }
      return;
    }
    close(false);
    prepare(input);
    var kind = kindOf(input);
    var now = new Date();
    var current = parse(kind, input.value) || { year: now.getFullYear(), month: now.getMonth(), day: now.getDate() };
    state = { input: input, kind: kind, year: current.year, month: current.month, day: current.day };
    popup = el("div", "picker-popup picker-" + kind);
    popup.id = "picker-popup";
    popup.setAttribute("role", "dialog");
    popup.setAttribute("aria-label", kind === "date" ? text.dialog : text.monthDialog);
    popup.addEventListener("keydown", onPopupKey);
    document.body.appendChild(popup);
    input.setAttribute("aria-expanded", "true");
    input.setAttribute("aria-controls", popup.id);
    render();
    position();
    if (focusGrid) {
      focusCurrent();
    }
  }

  function close(restoreFocus) {
    if (!popup) {
      return;
    }
    var input = state.input;
    popup.remove();
    popup = null;
    state = null;
    input.setAttribute("aria-expanded", "false");
    input.removeAttribute("aria-controls");
    if (restoreFocus) {
      input.focus();
    }
  }

  // choose は year・month・day を入力欄に入れ、変更を知らせて閉じます。
  function choose(year, month, day) {
    var input = state.input;
    input.value = format(state.kind, year, month, day);
    close(true);
    input.dispatchEvent(new Event("input", { bubbles: true }));
    input.dispatchEvent(new Event("change", { bubbles: true }));
  }

  function clearValue() {
    var input = state.input;
    input.value = "";
    close(true);
    input.dispatchEvent(new Event("input", { bubbles: true }));
    input.dispatchEvent(new Event("change", { bubbles: true }));
  }

  function render() {
    popup.textContent = "";
    if (state.kind === "date") {
      renderDays();
    } else {
      renderMonths();
    }
    var footer = el("div", "picker-footer");
    var now = new Date();
    if (state.kind === "date") {
      footer.appendChild(actionButton(text.today, function () {
        choose(now.getFullYear(), now.getMonth(), now.getDate());
      }));
    } else {
      footer.appendChild(actionButton(text.thisMonth, function () {
        choose(now.getFullYear(), now.getMonth(), 1);
      }));
    }
    if (!state.input.required) {
      footer.appendChild(actionButton(text.clear, clearValue));
    }
    footer.appendChild(actionButton(text.close, function () {
      close(true);
    }));
    popup.appendChild(footer);
  }

  function renderDays() {
    var header = el("div", "picker-header");
    header.appendChild(navButton(text.prevMonth, "‹", function () { moveMonth(-1, true); }));
    var title = el("div", "picker-title", titleFormat.format(new Date(state.year, state.month, 1)));
    title.id = "picker-title";
    title.setAttribute("aria-live", "polite");
    header.appendChild(title);
    header.appendChild(navButton(text.nextMonth, "›", function () { moveMonth(1, true); }));
    popup.appendChild(header);

    var table = el("table", "picker-grid");
    table.setAttribute("role", "grid");
    table.setAttribute("aria-labelledby", "picker-title");
    var thead = el("thead");
    var headRow = el("tr");
    for (var w = 0; w < 7; w++) {
      // 2023-01-01 は日曜日。日曜始まりで曜日名を作る。
      var th = el("th", w === 0 ? "picker-sun" : w === 6 ? "picker-sat" : "", weekdayFormat.format(new Date(2023, 0, 1 + w)));
      th.setAttribute("scope", "col");
      th.setAttribute("abbr", formatter({ weekday: "long" }).format(new Date(2023, 0, 1 + w)));
      headRow.appendChild(th);
    }
    thead.appendChild(headRow);
    table.appendChild(thead);

    var tbody = el("tbody");
    var first = new Date(state.year, state.month, 1);
    var start = new Date(state.year, state.month, 1 - first.getDay());
    var selected = parse("date", state.input.value);
    var now = new Date();
    for (var r = 0; r < 6; r++) {
      var row = el("tr");
      for (var c = 0; c < 7; c++) {
        var d = new Date(start.getFullYear(), start.getMonth(), start.getDate() + r * 7 + c);
        var td = el("td");
        td.setAttribute("role", "gridcell");
        var b = el("button", "picker-day", String(d.getDate()));
        b.type = "button";
        b.tabIndex = -1;
        b.setAttribute("aria-label", longDateFormat.format(d));
        b.dataset.year = d.getFullYear();
        b.dataset.month = d.getMonth();
        b.dataset.day = d.getDate();
        if (d.getMonth() !== state.month) {
          b.classList.add("picker-outside");
        }
        if (c === 0) {
          b.classList.add("picker-sun");
        } else if (c === 6) {
          b.classList.add("picker-sat");
        }
        if (d.getFullYear() === now.getFullYear() && d.getMonth() === now.getMonth() && d.getDate() === now.getDate()) {
          b.classList.add("picker-today");
          b.setAttribute("aria-current", "date");
        }
        if (selected && d.getFullYear() === selected.year && d.getMonth() === selected.month && d.getDate() === selected.day) {
          b.classList.add("picker-selected");
          td.setAttribute("aria-selected", "true");
        }
        if (d.getMonth() === state.month && d.getDate() === state.day) {
          b.tabIndex = 0;
          b.classList.add("picker-focus");
        }
        b.addEventListener("click", onDayClick);
        td.appendChild(b);
        row.appendChild(td);
      }
      tbody.appendChild(row);
    }
    table.appendChild(tbody);
    popup.appendChild(table);
  }

  function onDayClick(event) {
    var b = event.currentTarget;
    choose(Number(b.dataset.year), Number(b.dataset.month), Number(b.dataset.day));
  }

  function renderMonths() {
    var header = el("div", "picker-header");
    header.appendChild(navButton(text.prevYear, "‹", function () { moveYear(-1, true); }));
    var title = el("div", "picker-title", yearFormat.format(new Date(state.year, 0, 1)));
    title.id = "picker-title";
    title.setAttribute("aria-live", "polite");
    header.appendChild(title);
    header.appendChild(navButton(text.nextYear, "›", function () { moveYear(1, true); }));
    popup.appendChild(header);

    var grid = el("div", "picker-months");
    grid.setAttribute("role", "grid");
    grid.setAttribute("aria-labelledby", "picker-title");
    var selected = parse("month", state.input.value);
    var now = new Date();
    for (var r = 0; r < 4; r++) {
      var row = el("div", "picker-month-row");
      row.setAttribute("role", "row");
      for (var c = 0; c < 3; c++) {
        var m = r * 3 + c;
        var cell = el("div");
        cell.setAttribute("role", "gridcell");
        var b = el("button", "picker-month", monthFormat.format(new Date(state.year, m, 1)));
        b.type = "button";
        b.tabIndex = m === state.month ? 0 : -1;
        b.setAttribute("aria-label", titleFormat.format(new Date(state.year, m, 1)));
        b.dataset.month = m;
        if (state.year === now.getFullYear() && m === now.getMonth()) {
          b.classList.add("picker-today");
          b.setAttribute("aria-current", "date");
        }
        if (selected && selected.year === state.year && selected.month === m) {
          b.classList.add("picker-selected");
          cell.setAttribute("aria-selected", "true");
        }
        if (m === state.month) {
          b.classList.add("picker-focus");
        }
        b.addEventListener("click", onMonthClick);
        cell.appendChild(b);
        row.appendChild(cell);
      }
      grid.appendChild(row);
    }
    popup.appendChild(grid);
  }

  function onMonthClick(event) {
    choose(state.year, Number(event.currentTarget.dataset.month), 1);
  }

  function focusCurrent() {
    if (!popup) {
      return;
    }
    var b = popup.querySelector(".picker-focus");
    if (b) {
      b.focus();
    }
  }

  // moveDays は表示中の位置を delta 日動かします。月をまたぐと描き直します。
  function moveDays(delta) {
    var d = new Date(state.year, state.month, state.day + delta);
    state.year = d.getFullYear();
    state.month = d.getMonth();
    state.day = d.getDate();
    render();
    focusCurrent();
  }

  function moveMonth(delta, keepFocusOnNav) {
    var target = new Date(state.year, state.month + delta, 1);
    state.year = target.getFullYear();
    state.month = target.getMonth();
    state.day = Math.min(state.day, daysIn(state.year, state.month));
    render();
    if (keepFocusOnNav) {
      var nav = popup.querySelectorAll(".picker-nav")[delta < 0 ? 0 : 1];
      if (nav) {
        nav.focus();
      }
    } else {
      focusCurrent();
    }
  }

  function moveYear(delta, keepFocusOnNav) {
    if (state.kind === "date") {
      moveMonth(delta * 12, keepFocusOnNav);
      return;
    }
    state.year += delta;
    render();
    if (keepFocusOnNav) {
      var nav = popup.querySelectorAll(".picker-nav")[delta < 0 ? 0 : 1];
      if (nav) {
        nav.focus();
      }
    } else {
      focusCurrent();
    }
  }

  function moveMonthCell(delta) {
    var m = state.month + delta;
    state.year += Math.floor(m / 12);
    state.month = ((m % 12) + 12) % 12;
    render();
    focusCurrent();
  }

  function onPopupKey(event) {
    if (event.key === "Escape") {
      event.preventDefault();
      close(true);
      return;
    }
    var onCell = event.target.classList &&
      (event.target.classList.contains("picker-day") || event.target.classList.contains("picker-month"));
    if (!onCell) {
      return;
    }
    var handled = true;
    if (state.kind === "date") {
      switch (event.key) {
        case "ArrowLeft": moveDays(-1); break;
        case "ArrowRight": moveDays(1); break;
        case "ArrowUp": moveDays(-7); break;
        case "ArrowDown": moveDays(7); break;
        case "Home": moveDays(-new Date(state.year, state.month, state.day).getDay()); break;
        case "End": moveDays(6 - new Date(state.year, state.month, state.day).getDay()); break;
        case "PageUp": event.shiftKey ? moveYear(-1, false) : moveMonth(-1, false); break;
        case "PageDown": event.shiftKey ? moveYear(1, false) : moveMonth(1, false); break;
        default: handled = false;
      }
    } else {
      switch (event.key) {
        case "ArrowLeft": moveMonthCell(-1); break;
        case "ArrowRight": moveMonthCell(1); break;
        case "ArrowUp": moveMonthCell(-3); break;
        case "ArrowDown": moveMonthCell(3); break;
        case "PageUp": moveYear(-1, false); break;
        case "PageDown": moveYear(1, false); break;
        default: handled = false;
      }
    }
    if (handled) {
      event.preventDefault();
    }
  }

  // position は入力欄の下に出し、画面からはみ出すなら上や内側へずらします。
  function position() {
    if (!popup) {
      return;
    }
    var rect = state.input.getBoundingClientRect();
    var width = popup.offsetWidth;
    var height = popup.offsetHeight;
    var left = rect.left;
    var maxLeft = document.documentElement.clientWidth - width - 8;
    left = Math.max(8, Math.min(left, maxLeft));
    var top = rect.bottom + 4;
    if (top + height > window.innerHeight - 8 && rect.top - height - 4 >= 8) {
      top = rect.top - height - 4;
    }
    popup.style.left = (left + window.scrollX) + "px";
    popup.style.top = (top + window.scrollY) + "px";
  }

  // 入力欄を押したら開きます。
  document.addEventListener("click", function (event) {
    if (isPickerInput(event.target)) {
      open(event.target, false);
    }
  });

  // 入力欄で ↓（または Alt+↓）を押すとカレンダーへ移ります。Esc で閉じます。
  document.addEventListener("keydown", function (event) {
    if (!isPickerInput(event.target)) {
      return;
    }
    if (event.key === "ArrowDown") {
      event.preventDefault();
      open(event.target, true);
    } else if (event.key === "Escape" && state && state.input === event.target) {
      event.preventDefault();
      close(false);
    }
  });

  document.addEventListener("focusin", function (event) {
    if (isPickerInput(event.target)) {
      prepare(event.target);
    }
    if (!popup) {
      return;
    }
    if (event.target !== state.input && !popup.contains(event.target)) {
      close(false);
    }
  });

  document.addEventListener("mousedown", function (event) {
    if (popup && event.target !== state.input && !popup.contains(event.target)) {
      close(false);
    }
  });

  // 入力を離れたら、読める書き方は YYYY-MM-DD / YYYY-MM に整えます。読めなければそのまま残し、サーバが知らせます。
  document.addEventListener("focusout", function (event) {
    var input = event.target;
    if (!isPickerInput(input) || input.value === "") {
      return;
    }
    var kind = kindOf(input);
    var parsed = parse(kind, input.value);
    if (!parsed) {
      return;
    }
    var normalized = format(kind, parsed.year, parsed.month, parsed.day);
    if (normalized !== input.value) {
      input.value = normalized;
    }
  }, true);

  window.addEventListener("resize", function () {
    close(false);
  });
  window.addEventListener("scroll", position, true);
})();
