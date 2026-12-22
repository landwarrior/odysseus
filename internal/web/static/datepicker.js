// 日付（YYYY-MM-DD）と年月（YYYY-MM）の入力欄に付けるカレンダーです。
// ブラウザ標準の type="date" / "month" は表示がブラウザの言語に固定されるため、画面の言語（html の lang）で出すために自作しています。
// 対象は input[data-picker="date"] と input[data-picker="month"] です。あとから足した行でも動くよう、document で受けます。
// 月名と曜日は Intl で lang から作り、ボタンの文言は body の data-picker-* 属性から読みます。
//
// 表示は 3 段です。日（days）→ 月（months）→ 年（years）。見出しを押すと 1 段上へ上がり、選ぶと下へ戻ります。
// 日付の欄は日から、年月の欄は月から始まります。
// 日の表では、日曜と登録済みの祝日・休業日（/holidays.json）を赤、土曜を青で出します。
(function () {
  "use strict";

  var lang = document.documentElement.getAttribute("lang") || "ja";
  var data = document.body ? document.body.dataset : {};
  var text = {
    dialog: data.pickerDialog || "",
    monthDialog: data.pickerMonthDialog || "",
    prevMonth: data.pickerPrevMonth || "",
    nextMonth: data.pickerNextMonth || "",
    prevYear: data.pickerPrevYear || "",
    nextYear: data.pickerNextYear || "",
    prevYears: data.pickerPrevYears || "",
    nextYears: data.pickerNextYears || "",
    chooseMonth: data.pickerChooseMonth || "",
    chooseYear: data.pickerChooseYear || "",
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
  var weekdayLongFormat = formatter({ weekday: "long" });
  var longDateFormat = formatter({ year: "numeric", month: "long", day: "numeric", weekday: "long" });

  var YEARS_PER_PAGE = 12;
  var popup = null;
  // state は開いているカレンダーです。input は対象の欄、kind は date か month、view は days / months / years。
  // year・month（0〜11）・day は、キーボードで移っている位置です。
  var state = null;
  // holidays は祝日・休業日です。キーは YYYY-MM-DD、値は名前。画面を読み込んだあと最初に開いたときに 1 度だけ取ります。
  // 取れるまでは null で、その間は祝日なしで描きます。届いたら、出ている日のボタンに印を足します。
  var holidays = null;
  var holidaysLoading = false;

  // loadHolidays は /holidays.json から祝日・休業日を取ります。取れなかったときは null のまま残し、次に開いたときにもう一度取ります。
  // ログインが切れていると、ログイン画面の HTML が返るので、JSON でなければ使いません。
  function loadHolidays() {
    if (holidays || holidaysLoading || !window.fetch) {
      return;
    }
    holidaysLoading = true;
    fetch("/holidays.json", { credentials: "same-origin", headers: { Accept: "application/json" } })
      .then(function (res) {
        var type = res.headers.get("Content-Type") || "";
        if (!res.ok || type.indexOf("application/json") < 0) {
          throw new Error("holidays: unexpected response");
        }
        return res.json();
      })
      .then(function (list) {
        var map = {};
        (list || []).forEach(function (h) {
          map[h.date] = h.name || "";
        });
        holidays = map;
        holidaysLoading = false;
        // 表は作り直さない。作り直すと、押している最中のボタンが消えてクリックが効かず、
        // 月送りや下のボタンにあるフォーカスも外れるため、今あるボタンに印を足すだけにする。
        if (popup) {
          popup.querySelectorAll(".picker-day").forEach(markHoliday);
        }
      })
      .catch(function () {
        holidaysLoading = false;
      });
  }

  // markHoliday は日のボタン b が祝日・休業日なら、赤くする印と名前を付けます。名前は登録データなので訳しません。
  // 日付は b の data-year・data-month（0〜11）・data-day から読みます。
  function markHoliday(b) {
    if (!holidays) {
      return;
    }
    var year = Number(b.dataset.year);
    var month = Number(b.dataset.month);
    var day = Number(b.dataset.day);
    var key = format("date", year, month, day);
    if (!Object.prototype.hasOwnProperty.call(holidays, key)) {
      return;
    }
    b.classList.add("picker-holiday");
    var name = holidays[key];
    if (name) {
      b.setAttribute("aria-label", longDateFormat.format(new Date(year, month, day)) + " " + name);
      b.title = name;
    }
  }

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

  function button(className, content, label, onClick) {
    var b = el("button", className, content);
    b.type = "button";
    if (label) {
      b.setAttribute("aria-label", label);
      b.title = label;
    }
    if (onClick) {
      b.addEventListener("click", onClick);
    }
    return b;
  }

  function open(input, focusGrid) {
    if (state && state.input === input) {
      if (focusGrid) {
        // 開いたあとに欄へ打った日があれば、そこへ移ってからカレンダーに入る。
        var typed = parse(state.kind, input.value);
        if (typed) {
          state.year = typed.year;
          state.month = typed.month;
          state.day = typed.day;
          render();
        }
        focusCurrent();
      }
      return;
    }
    close(false);
    prepare(input);
    var kind = kindOf(input);
    var now = new Date();
    var current = parse(kind, input.value) || { year: now.getFullYear(), month: now.getMonth(), day: now.getDate() };
    state = {
      input: input, kind: kind, view: kind === "date" ? "days" : "months",
      year: current.year, month: current.month, day: current.day
    };
    popup = el("div", "picker-popup");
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
    if (kind === "date") {
      loadHolidays();
    }
  }

  // close はカレンダーを閉じます。開いている間に止めておいた change があれば、ここで知らせます。
  function close(restoreFocus) {
    if (!popup) {
      return;
    }
    var input = state.input;
    var changed = state.changed;
    popup.remove();
    popup = null;
    state = null;
    input.setAttribute("aria-expanded", "false");
    input.removeAttribute("aria-controls");
    if (restoreFocus) {
      input.focus();
    }
    if (changed) {
      notify(input);
    }
  }

  function notify(input) {
    input.dispatchEvent(new Event("input", { bubbles: true }));
    input.dispatchEvent(new Event("change", { bubbles: true }));
  }

  // choose は year・month・day を入力欄に入れ、変更を知らせて閉じます。
  function choose(year, month, day) {
    var input = state.input;
    input.value = format(state.kind, year, month, day);
    state.changed = true;
    close(true);
  }

  function clearValue() {
    var input = state.input;
    input.value = "";
    state.changed = true;
    close(true);
  }

  // setView は表示の段を view に替えて描き直し、位置を合わせて今の項目へフォーカスします。
  function setView(view) {
    state.view = view;
    render();
    position();
    focusCurrent();
  }

  function render() {
    popup.textContent = "";
    popup.className = "picker-popup picker-view-" + state.view;
    if (state.view === "days") {
      renderDays();
    } else if (state.view === "months") {
      renderMonths();
    } else {
      renderYears();
    }
    var footer = el("div", "picker-footer");
    var now = new Date();
    if (state.kind === "date") {
      footer.appendChild(button("picker-action", text.today, "", function () {
        choose(now.getFullYear(), now.getMonth(), now.getDate());
      }));
    } else {
      footer.appendChild(button("picker-action", text.thisMonth, "", function () {
        choose(now.getFullYear(), now.getMonth(), 1);
      }));
    }
    if (!state.input.required) {
      footer.appendChild(button("picker-action", text.clear, "", clearValue));
    }
    footer.appendChild(button("picker-action", text.close, "", function () {
      close(true);
    }));
    popup.appendChild(footer);
  }

  // header は前へ・見出し・次へ の行を作ります。upView があれば見出しはその段へ上がるボタンです。
  function header(title, upView, upLabel, prevLabel, nextLabel, step) {
    var row = el("div", "picker-header");
    row.appendChild(button("picker-nav", "‹", prevLabel, function () { page(-step); }));
    var t;
    if (upView) {
      t = button("picker-title picker-title-button", title, upLabel, function () { setView(upView); });
      t.setAttribute("aria-label", title + " — " + upLabel);
    } else {
      t = el("div", "picker-title", title);
    }
    t.id = "picker-title";
    row.appendChild(t);
    row.appendChild(button("picker-nav", "›", nextLabel, function () { page(step); }));
    popup.appendChild(row);
  }

  function renderDays() {
    header(titleFormat.format(new Date(state.year, state.month, 1)), "months", text.chooseMonth, text.prevMonth, text.nextMonth, 1);

    var table = el("table", "picker-grid");
    table.setAttribute("role", "grid");
    table.setAttribute("aria-labelledby", "picker-title");
    var thead = el("thead");
    var headRow = el("tr");
    for (var w = 0; w < 7; w++) {
      // 2023-01-01 は日曜日。日曜始まりで曜日名を作る。
      var day = new Date(2023, 0, 1 + w);
      var th = el("th", w === 0 ? "picker-sun" : w === 6 ? "picker-sat" : "", weekdayFormat.format(day));
      th.setAttribute("scope", "col");
      th.setAttribute("abbr", weekdayLongFormat.format(day));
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
        var b = button("picker-day", String(d.getDate()), "", onDayClick);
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
        markHoliday(b);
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

  // cellGrid は 3 列 × 4 行のボタン表を作ります。items は { label, aria, value, today, selected, focus } です。
  function cellGrid(items, onClick) {
    var grid = el("div", "picker-cells");
    grid.setAttribute("role", "grid");
    grid.setAttribute("aria-labelledby", "picker-title");
    for (var r = 0; r < items.length / 3; r++) {
      var row = el("div", "picker-cell-row");
      row.setAttribute("role", "row");
      for (var c = 0; c < 3; c++) {
        var item = items[r * 3 + c];
        var cell = el("div");
        cell.setAttribute("role", "gridcell");
        var b = button("picker-cell", item.label, "", onClick);
        b.setAttribute("aria-label", item.aria);
        b.tabIndex = item.focus ? 0 : -1;
        b.dataset.value = item.value;
        if (item.today) {
          b.classList.add("picker-today");
          b.setAttribute("aria-current", "date");
        }
        if (item.selected) {
          b.classList.add("picker-selected");
          cell.setAttribute("aria-selected", "true");
        }
        if (item.focus) {
          b.classList.add("picker-focus");
        }
        cell.appendChild(b);
        row.appendChild(cell);
      }
      grid.appendChild(row);
    }
    popup.appendChild(grid);
  }

  function renderMonths() {
    header(yearFormat.format(new Date(state.year, 0, 1)), "years", text.chooseYear, text.prevYear, text.nextYear, 12);
    var selected = parse(state.kind, state.input.value);
    var now = new Date();
    var items = [];
    for (var m = 0; m < 12; m++) {
      var first = new Date(state.year, m, 1);
      items.push({
        label: monthFormat.format(first), aria: titleFormat.format(first), value: m,
        today: state.year === now.getFullYear() && m === now.getMonth(),
        selected: !!selected && selected.year === state.year && selected.month === m,
        focus: m === state.month
      });
    }
    cellGrid(items, onMonthClick);
  }

  // onMonthClick は、年月の欄ならその月に決め、日付の欄ならその月の日の表へ戻ります。
  function onMonthClick(event) {
    var m = Number(event.currentTarget.dataset.value);
    if (state.kind === "month") {
      choose(state.year, m, 1);
      return;
    }
    state.month = m;
    state.day = Math.min(state.day, daysIn(state.year, m));
    setView("days");
  }

  function yearPageStart(year) {
    return Math.floor(year / YEARS_PER_PAGE) * YEARS_PER_PAGE;
  }

  function renderYears() {
    var startYear = yearPageStart(state.year);
    var range = yearFormat.format(new Date(startYear, 0, 1)) + " – " + yearFormat.format(new Date(startYear + YEARS_PER_PAGE - 1, 0, 1));
    header(range, "", "", text.prevYears, text.nextYears, 12 * YEARS_PER_PAGE);
    var selected = parse(state.kind, state.input.value);
    var now = new Date();
    var items = [];
    for (var i = 0; i < YEARS_PER_PAGE; i++) {
      var y = startYear + i;
      var label = yearFormat.format(new Date(y, 0, 1));
      items.push({
        label: label, aria: label, value: y,
        today: y === now.getFullYear(),
        selected: !!selected && selected.year === y,
        focus: y === state.year
      });
    }
    cellGrid(items, onYearClick);
  }

  function onYearClick(event) {
    state.year = Number(event.currentTarget.dataset.value);
    state.day = Math.min(state.day, daysIn(state.year, state.month));
    setView("months");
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

  // shiftMonths は位置を delta か月動かします。日は、その月の末日を超えないようにします。
  function shiftMonths(delta) {
    var target = new Date(state.year, state.month + delta, 1);
    state.year = target.getFullYear();
    state.month = target.getMonth();
    state.day = Math.min(state.day, daysIn(state.year, state.month));
  }

  // page は前へ・次へのボタンです。months か月ぶん動かし、押したボタンにフォーカスを残します。
  function page(months) {
    shiftMonths(months);
    render();
    var nav = popup.querySelectorAll(".picker-nav")[months < 0 ? 0 : 1];
    if (nav) {
      nav.focus();
    }
  }

  // move はキーボードで位置を動かします。days は日数、months は月数です。
  function move(days, months) {
    if (months) {
      shiftMonths(months);
    }
    if (days) {
      var d = new Date(state.year, state.month, state.day + days);
      state.year = d.getFullYear();
      state.month = d.getMonth();
      state.day = d.getDate();
    }
    render();
    focusCurrent();
  }

  function onPopupKey(event) {
    if (event.key === "Escape") {
      event.preventDefault();
      close(true);
      return;
    }
    var cl = event.target.classList;
    if (!cl || !(cl.contains("picker-day") || cl.contains("picker-cell"))) {
      return;
    }
    var weekday = new Date(state.year, state.month, state.day).getDay();
    var keys;
    if (state.view === "days") {
      keys = {
        ArrowLeft: [-1, 0], ArrowRight: [1, 0], ArrowUp: [-7, 0], ArrowDown: [7, 0],
        Home: [-weekday, 0], End: [6 - weekday, 0],
        PageUp: [0, event.shiftKey ? -12 : -1], PageDown: [0, event.shiftKey ? 12 : 1]
      };
    } else if (state.view === "months") {
      keys = {
        ArrowLeft: [0, -1], ArrowRight: [0, 1], ArrowUp: [0, -3], ArrowDown: [0, 3],
        PageUp: [0, -12], PageDown: [0, 12]
      };
    } else {
      keys = {
        ArrowLeft: [0, -12], ArrowRight: [0, 12], ArrowUp: [0, -36], ArrowDown: [0, 36],
        PageUp: [0, -12 * YEARS_PER_PAGE], PageDown: [0, 12 * YEARS_PER_PAGE]
      };
    }
    var step = keys[event.key];
    if (!step) {
      return;
    }
    event.preventDefault();
    move(step[0], step[1]);
  }

  // position は入力欄の下に出し、画面からはみ出すなら上や内側へずらします。
  function position() {
    if (!popup) {
      return;
    }
    var rect = state.input.getBoundingClientRect();
    var width = popup.offsetWidth;
    var height = popup.offsetHeight;
    var maxLeft = document.documentElement.clientWidth - width - 8;
    var left = Math.max(8, Math.min(rect.left, maxLeft));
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

  // 入力欄で ↓ を押すとカレンダーへ移ります。Esc で閉じます。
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

  // 欄に打ったあとカレンダーへ移ると（↓ や日を押す）、欄からフォーカスが外れてブラウザが change を出します。
  // 実績画面の日付のように change で送るフォーム（data-autosubmit）は、それで選ぶ前に送られてしまいます。
  // そこで、カレンダーが開いている間のブラウザの change は止めておき、閉じるときに 1 度だけ知らせます。
  // 捕捉の段で受けるので、app.js など他の change の処理より先に止まります。
  document.addEventListener("change", function (event) {
    if (event.isTrusted && state && event.target === state.input) {
      event.stopImmediatePropagation();
      state.changed = true;
    }
  }, true);

  document.addEventListener("focusin", function (event) {
    if (isPickerInput(event.target)) {
      prepare(event.target);
    }
    if (popup && event.target !== state.input && !popup.contains(event.target)) {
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
