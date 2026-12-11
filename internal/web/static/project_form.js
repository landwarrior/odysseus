// project_form.js はプロジェクトの作成・編集画面で、工程行とタスク行の追加・削除・並べ替えと、
// タスク見積の合計を扱います。CSP でインラインのスクリプトを禁じているため、テンプレートから分けています。
(function () {
  if (!document.getElementById("lines")) {
    return;
  }
  function syncTaskProcessIds(line) {
    var select = line.querySelector(".process-select");
    var pid = select ? select.value : "";
    line.querySelectorAll(".task-process-id").forEach(function (input) {
      input.value = pid;
    });
    syncTaskSum(line);
    refreshTaskMoves(line.querySelector(".task-list"));
  }
  function syncTaskSum(line) {
    var days = line.querySelector(".line-days-input");
    var sumEl = line.querySelector(".line-days-sum");
    if (!days || !sumEl) return;
    var sum = 0;
    line.querySelectorAll(".task-row").forEach(function (row) {
      var name = row.querySelector('input[name="task_name"]');
      var td = row.querySelector('input[name="task_days"]');
      if (!name || !name.value.trim()) return;
      var v = parseFloat(td && td.value ? td.value : "0");
      if (!isNaN(v)) sum += v;
    });
    var text = (Math.round(sum * 10) / 10).toFixed(1);
    days.value = text;
    sumEl.textContent = text;
  }
  function refreshTaskMoves(list) {
    if (!list) return;
    var rows = list.querySelectorAll(".task-row");
    rows.forEach(function (row, i) {
      var up = row.querySelector(".move-task-up");
      var down = row.querySelector(".move-task-down");
      if (up) up.disabled = i === 0;
      if (down) down.disabled = i === rows.length - 1;
    });
  }
  document.getElementById("add-line").addEventListener("click", function () {
    var node = document.getElementById("line-row").content.cloneNode(true);
    document.getElementById("lines").appendChild(node);
    var line = document.getElementById("lines").lastElementChild;
    refreshTaskMoves(line.querySelector(".task-list"));
  });
  document.getElementById("lines").addEventListener("click", function (event) {
    if (event.target.closest(".remove-line")) {
      event.target.closest(".project-line").remove();
      return;
    }
    if (event.target.closest(".add-task")) {
      var line = event.target.closest(".project-line");
      var node = document.getElementById("task-row").content.cloneNode(true);
      line.querySelector(".task-list").appendChild(node);
      syncTaskProcessIds(line);
      return;
    }
    if (event.target.closest(".remove-task")) {
      var line = event.target.closest(".project-line");
      var list = line.querySelector(".task-list");
      event.target.closest(".task-row").remove();
      if (!list.querySelector(".task-row")) {
        var node = document.getElementById("task-row").content.cloneNode(true);
        list.appendChild(node);
        syncTaskProcessIds(line);
      } else {
        syncTaskSum(line);
        refreshTaskMoves(list);
      }
      return;
    }
    var up = event.target.closest(".move-task-up");
    var down = event.target.closest(".move-task-down");
    if (up || down) {
      var row = event.target.closest(".task-row");
      var list = event.target.closest(".task-list");
      if (!row || !list) return;
      if (up && row.previousElementSibling) {
        list.insertBefore(row, row.previousElementSibling);
      }
      if (down && row.nextElementSibling) {
        list.insertBefore(row.nextElementSibling, row);
      }
      refreshTaskMoves(list);
    }
  });
  document.getElementById("lines").addEventListener("change", function (event) {
    var line = event.target.closest(".project-line");
    if (!line) return;
    if (event.target.classList.contains("process-select")) {
      syncTaskProcessIds(line);
    }
    if (event.target.name === "task_name" || event.target.name === "task_days") {
      syncTaskSum(line);
    }
  });
  document.getElementById("lines").addEventListener("input", function (event) {
    var line = event.target.closest(".project-line");
    if (!line) return;
    if (event.target.name === "task_name" || event.target.name === "task_days") {
      syncTaskSum(line);
    }
  });
  document.querySelectorAll(".project-line").forEach(syncTaskProcessIds);
})();
