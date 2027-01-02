// The live reveal of a team draw (RFC-009 §3.3): the result is already
// stored; this only shows it one name at a time, for a stream.
(function () {
  var root = document.querySelector('[data-reveal]');
  if (!root) return;
  var steps = Array.prototype.slice.call(root.querySelectorAll('[data-steps] li'));
  var teams = root.querySelectorAll('[data-team][class~="rv-team"]');
  var now = root.querySelector('[data-now]');
  var count = root.querySelector('[data-count]');
  var next = root.querySelector('[data-next]');
  var shown = 0;

  function place(i, animate) {
    var s = steps[i];
    var team = teams[Number(s.getAttribute('data-team'))];
    if (!team) return;
    var li = document.createElement('li');
    var lv = s.getAttribute('data-level');
    li.textContent = s.textContent;
    if (lv) {
      var b = document.createElement('span');
      b.className = 'badge lvl';
      b.textContent = lv;
      li.appendChild(document.createTextNode(' '));
      li.appendChild(b);
    }
    if (animate) li.className = 'rv-new';
    team.querySelector('[data-slots]').appendChild(li);
    root.querySelectorAll('.rv-team.on').forEach(function (t) { t.classList.remove('on'); });
    team.classList.add('on');
    if (animate) {
      now.textContent = s.textContent + ' → ' + team.querySelector('h2').textContent;
    }
  }
  function update() {
    count.textContent = shown + ' / ' + steps.length;
    next.disabled = shown >= steps.length;
  }
  next.addEventListener('click', function () {
    if (shown >= steps.length) return;
    place(shown, true);
    shown++;
    update();
  });
  root.querySelector('[data-all]').addEventListener('click', function () {
    while (shown < steps.length) { place(shown, false); shown++; }
    now.textContent = ' ';
    update();
  });
  root.querySelector('[data-reset]').addEventListener('click', function () {
    root.querySelectorAll('[data-slots]').forEach(function (o) { o.textContent = ''; });
    root.querySelectorAll('.rv-team.on').forEach(function (t) { t.classList.remove('on'); });
    shown = 0;
    now.textContent = ' ';
    update();
  });
  document.addEventListener('keydown', function (e) {
    if ((e.key === ' ' || e.key === 'ArrowRight') && e.target === document.body) { e.preventDefault(); next.click(); }
  });
  update();
})();
