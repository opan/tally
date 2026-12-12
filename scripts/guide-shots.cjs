// Generates the user guide's screenshots (static/guide/{id,en}/*.jpg).
//
// Run it against a tally with an EMPTY database and AUTH_PROVIDER=local: it
// signs up a demo admin and seeds a fictional club. See README "User guide".
//
//   node scripts/guide-shots.cjs <path to playwright-core> [base URL]
const { chromium } = require(process.argv[2]);
const path = require('path');

const B = process.argv[3] || 'http://localhost:8095';
const OUT = path.join(__dirname, '..', 'static', 'guide');
const SHEET = path.join(__dirname, 'guide-sheet.xlsx');
const ROSTER = path.join(__dirname, 'guide-roster.xlsx'); // member list for the Pemain import
const SLUG = 'badminton-sampai-pingsan';
const T = `${B}/t/${SLUG}`;
const NAMES = ['Jacque Oui', 'Prabski', 'Bahlul', 'Mas Gembul', 'Tante Smash', 'Om Netting',
  'Si Lob', 'Dewi Dropshot', 'Koh Backhand', 'Mbak Servis', 'Pak Rally', 'Bang Defense'];

// Deterministic "random" scores, so reruns look alike.
let seed = 7;
const rnd = (lo, hi) => { seed = (seed * 9301 + 49297) % 233280; return lo + Math.floor(seed / 233280 * (hi - lo + 1)); };

(async () => {
  // A browser per language, so native date fields read like it (01/11/2026
  // in Indonesian); Chromium takes that format from --lang, not the context.
  let browser;
  const newPage = async (locale) => {
    if (browser) await browser.close();
    browser = await chromium.launch({ args: ['--lang=' + locale],
      env: { ...process.env, LANG: locale.replace('-', '_') + '.UTF-8', LANGUAGE: locale } });
    // Dark, as the guide always showed it; pages now follow the device's setting.
    const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, locale, colorScheme: 'dark' });
    const p = await ctx.newPage();
    p.on('dialog', d => d.accept());
    return p;
  };
  let page = await newPage('id-ID');
  const go = async (url) => { await page.goto(url); await page.waitForLoadState('networkidle'); };
  const post = async (url, form, multipart) => {
    const res = await page.request.post(url, multipart ? { multipart: form, maxRedirects: 5 } : { form, maxRedirects: 5 });
    if (res.status() >= 400) throw new Error(`POST ${url}: ${res.status()}`);
    return res;
  };
  const submit = (sel) => Promise.all([page.waitForNavigation(), page.click(sel)]);

  // --- Seed ---
  await go(B + '/lang/id?next=/');
  await post(B + '/register', { username: 'demo', password: 'demo-password', password2: 'demo-password' });
  await post(B + '/tallies', { name: 'Badminton Sampai Pingsan', slug: SLUG, template: 'badminton_doubles',
    description: 'Main bareng tiap Minggu pagi.' });
  await post(T + '/players', { names: NAMES.join('\n') });
  // A player with their own account, for the player-link shots (RFC-002).
  await page.request.post(B + '/logout');
  await post(B + '/register', { username: 'prabski', password: 'demo-password', password2: 'demo-password' });
  await page.request.post(B + '/logout');
  await post(B + '/login', { username: 'demo', password: 'demo-password' });
  await post(T + '/periods', { name: 'Musim #1', starts_on: '2026-10-01', ends_on: '2026-12-31',
    format: 'continuous', target: '42', game_target: '21', win_bonus: '0' });
  await post(T + '/settings', { name: 'Badminton Sampai Pingsan', description: 'Main bareng tiap Minggu pagi.', visibility: 'link' });
  await post(T + '/branding', { title1: '', title2: '', badge: 'Badminton Sampai Pingsan', footer: 'Sehat bareng, seru bareng' }, true);
  // Levels, gender and member or guest (RFC-006), for the Pemain shots.
  await post(T + '/levels', { action: 'default' });
  const PROFILES = {
    'Jacque Oui': ['A', 'm', 'member'], 'Prabski': ['A+', 'm', 'member'], 'Bahlul': ['B', 'm', 'member'],
    'Mas Gembul': ['B+', 'm', 'guest'], 'Tante Smash': ['A', 'f', 'member'], 'Om Netting': ['C', 'm', 'member'],
    'Si Lob': ['B', 'm', 'guest'], 'Dewi Dropshot': ['B+', 'f', 'member'], 'Koh Backhand': ['A', 'm', 'member'],
    'Mbak Servis': ['B', 'f', 'member'], 'Pak Rally': ['C', 'm', 'guest'], 'Bang Defense': ['B+', 'm', 'member'],
  };
  await go(T + '/players');
  const rows = await page.$$eval('li.prow', lis => lis.map(li => [
    li.querySelector('form input[name=name]').value, li.querySelector('form').getAttribute('action')]));
  for (const [name, action] of rows) {
    const [level, gender, membership] = PROFILES[name];
    await post(B + action, { action: 'profile', level, gender, membership });
  }

  const startDay = async (date) => {
    await go(T + '/play');
    await page.fill('#playDate', date);
    await submit('form.startday button[type=submit]');
    return page.url().split('?')[0];
  };
  // A play day recorded per player on the Poin tab, like the club's sheet.
  const pointsDay = async (date, plays) => {
    const url = await startDay(date);
    await go(url + '?tab=poin');
    for (const [name, pts] of plays) {
      await page.fill('#poin input[name=player]', name);
      await page.fill('#poin input[name=points]', String(pts));
      await submit('#poin .sf-add');
    }
    return url;
  };
  // A play day with shuffled matches on the Pertandingan tab.
  const matchDay = async (date, absent, scoredRounds, leaveOnCourt) => {
    const url = await startDay(date);
    await go(url + '?tab=match');
    await page.locator('details:has(form[action$="/setup"])').evaluate(d => d.open = true);
    await page.selectOption('form[action$="/setup"] select[name=courts]', '2');
    await page.click('form[action$="/setup"] [data-check-all=present]');
    for (const name of absent) await page.uncheck(`form[action$="/setup"] label.att:has-text("${name}") input`);
    await submit('form[action$="/setup"] button[type=submit]');
    for (let i = 0; i < scoredRounds; i++) {
      await post(url + '/shuffle', {});
      await go(url + '?tab=match');
      for (let c = 0; c < 2; c++) {
        const court = page.locator('#court article.court').first();
        const win = rnd(0, 1), lose = rnd(24, 40);
        await court.locator('input[name=s0_0]').fill(String(win ? 42 : lose));
        await court.locator('input[name=s1_0]').fill(String(win ? lose : 42));
        await Promise.all([page.waitForNavigation(), court.locator('button.primary').click()]);
      }
    }
    if (leaveOnCourt) await post(url + '/shuffle', {});
    return url;
  };
  const sheetPlays = (who, n) => who.flatMap(name => Array.from({ length: n }, () => [name, rnd(0, 2) ? 42 : rnd(22, 41)]));
  await matchDay('2026-10-04', ['Bang Defense'], 3, false);
  const day2 = await pointsDay('2026-10-11', sheetPlays(NAMES.slice(0, 8), 3));
  await page.locator('#awards details').evaluate(d => d.open = true);
  await page.fill('.extraform input[name=player]', 'Tante Smash');
  await page.fill('.extraform input[name=points]', '10');
  await page.fill('.extraform input[name=reason]', 'Juara turnamen antarklub');
  await submit('.extraform .sf-add');
  // Iuran (RFC-004) on the same play day.
  await post(day2 + '/fee', { fee: '50000' });
  for (const [player, method, note] of [['Jacque Oui', 'free', 'pelatih'], ['Prabski', 'transfer', ''],
    ['Bahlul', 'cash', ''], ['Mas Gembul', 'cash', ''], ['Tante Smash', 'transfer', 'BCA'], ['Om Netting', 'cash', '']]) {
    await post(day2 + '/payments', { player, method, note });
  }
  await pointsDay('2026-10-22', sheetPlays(NAMES.slice(2, 10), 2));
  const day4 = await matchDay('2026-10-25', ['Si Lob'], 3, true);

  // --- Capture, once per language ---
  // The phone's fixed menu bar would cover tall elements; only the "menu" shot shows it.
  const shot = async (lang, name, locator) => {
    await page.evaluate(() => document.querySelector('.menubar')?.style.setProperty('display', 'none'));
    await locator.first().scrollIntoViewIfNeeded();
    await locator.first().screenshot({ path: path.join(OUT, lang, name + '.jpg'), type: 'jpeg', quality: 72 });
  };
  for (const [lang, locale] of [['id', 'id-ID'], ['en', 'en-GB']]) {
    page = await newPage(locale);
    await post(B + '/login', { username: 'demo', password: 'demo-password' });
    await go(`${B}/lang/${lang}?next=/`);

    await page.fill('#tallyName', lang === 'id' ? 'Badminton Sampai Pingsan' : 'Sunday Smashers');
    await page.dispatchEvent('#tallyName', 'input');
    await shot(lang, 'create', page.locator('#new'));

    await go(T + '/players');
    await shot(lang, 'players', page.locator('main section.card').nth(0));
    await shot(lang, 'player-list', page.locator('main section.card').nth(1));
    const first = page.locator('main section.card').nth(1).locator('li.prow').first();
    await first.locator('details.pmenu').evaluate(d => d.open = true);
    await shot(lang, 'player-edit', first);
    // Filtered to guests, two ticked, the bulk bar filled in (not saved).
    await go(T + '/players?status=guest');
    const list = page.locator('#daftar');
    await list.locator('input.pick').nth(0).check();
    await list.locator('input.pick').nth(1).check();
    await list.locator('#bulk select[name=level]').selectOption('B');
    await list.locator('#bulk select[name=membership]').selectOption('member');
    await shot(lang, 'player-bulk', list);
    // The member list import's preview (not confirmed).
    await go(T + '/players/import');
    await page.setInputFiles('input[name=sheet]', ROSTER);
    await submit('form[enctype] button[type=submit]');
    await page.evaluate(() => document.querySelector('.menubar')?.style.setProperty('display', 'none'));
    const rosterClip = await page.evaluate(() => {
      const cards = [...document.querySelectorAll('main section.card')];
      const a = cards[0].getBoundingClientRect(), b = cards[cards.length - 1].getBoundingClientRect();
      return { x: a.left, y: a.top + window.scrollY, width: a.width, height: b.bottom - a.top };
    });
    await page.screenshot({ path: path.join(OUT, lang, 'roster-import.jpg'), type: 'jpeg', quality: 72, clip: rosterClip, fullPage: true });

    await go(T + '/periods#baru'); // the new season form opens from its button, or from #baru
    await shot(lang, 'season', page.locator('#baru section.card'));
    await go(T + '/periods');
    await submit('.periodrow a strong');
    await shot(lang, 'season-weeks', page.locator('main section.card:has(.weeks)').first());

    await go(page.url() + '/import');
    await page.setInputFiles('input[name=sheet]', SHEET);
    await submit('form[enctype] button[type=submit]');
    // Preview, new players and notes together, without the confirm button.
    const clip = await page.evaluate(() => {
      const cards = [...document.querySelectorAll('main section.card')].slice(0, 3);
      const top = cards[0].getBoundingClientRect().top + window.scrollY;
      const last = cards[cards.length - 1].getBoundingClientRect();
      const left = cards[0].getBoundingClientRect().left;
      return { x: left, y: top, width: cards[0].getBoundingClientRect().width, height: last.bottom + window.scrollY - top };
    });
    await page.screenshot({ path: path.join(OUT, lang, 'import.jpg'), type: 'jpeg', quality: 72, clip, fullPage: true });

    await go(T + '/play');
    await page.fill('#playDate', '2026-11-01');
    await page.locator('main h2').first().click(); // blur the date field
    await shot(lang, 'start-day', page.locator('#mulai'));

    await go(day2 + '?tab=poin');
    await shot(lang, 'day-tabs', page.locator('.daytabs'));
    await page.fill('#poin input[name=player]', 'Prabski');
    await page.fill('#poin input[name=points]', '38');
    await page.locator('#poin h2').click();
    await shot(lang, 'points', page.locator('#poin'));
    await shot(lang, 'today', page.locator('#today'));
    await page.locator('#awards details').evaluate(d => d.open = true);
    await shot(lang, 'awards', page.locator('#awards'));
    await page.fill('#iuran input[name=player]', 'Si Lob');
    await page.locator('#iuran h2').click();
    await shot(lang, 'pay-card', page.locator('#iuran'));

    // The Iuran page: totals and the play day's list.
    await go(T + '/iuran');
    const payClip = await page.evaluate(() => {
      const a = document.querySelector('.paystats').getBoundingClientRect();
      const b = document.querySelector('section.payday').getBoundingClientRect();
      return { x: a.left, y: a.top + window.scrollY, width: a.width, height: b.bottom - a.top };
    });
    await page.screenshot({ path: path.join(OUT, lang, 'pay-history.jpg'), type: 'jpeg', quality: 72, clip: payClip, fullPage: true });

    await go(day4 + '?tab=match');
    await shot(lang, 'courts', page.locator('#court'));
    await page.locator('#court details.mf-swap').first().evaluate(d => d.open = true);
    await shot(lang, 'swap', page.locator('#court article.court').first());
    await page.locator('#court details.mf-swap').first().evaluate(d => d.open = false);
    await shot(lang, 'done', page.locator('#done'));
    await go(day4 + '?tab=poin'); // the last tab used is remembered; leave it on Poin

    await go(T);
    await shot(lang, 'board', page.locator('.boardcard'));
    await shot(lang, 'share', page.locator('main section.card').last());

    // The tally menu (RFC-005): the bottom bar with Lainnya open.
    await go(T);
    await page.click('.menubar button[popovertarget]');
    await page.screenshot({ path: path.join(OUT, lang, 'menu.jpg'), type: 'jpeg', quality: 72,
      clip: { x: 0, y: 844 - 300, width: 390, height: 300 } });

    await go(T + '/poster');
    await page.evaluate(() => document.fonts.ready);
    await page.waitForTimeout(500);
    await shot(lang, 'poster', page.locator('#posterFrame'));

    await go(T + '/settings');
    await shot(lang, 'branding', page.locator('#poster'));
    await shot(lang, 'visibility', page.locator('main section.card').first());
    await shot(lang, 'levels', page.locator('#level'));

    await go(T);
    await Promise.all([page.waitForNavigation(), page.click('.board td.pname a >> nth=0')]);
    await page.waitForLoadState('networkidle');
    await page.screenshot({ path: path.join(OUT, lang, 'player.jpg'), type: 'jpeg', quality: 72 });

    // Player links: the admin's invite form, then the player's home page.
    await go(T + '/players');
    await page.locator('#hubungkan details').evaluate(d => d.open = true);
    await page.fill('#hubungkan input[name=player]', 'Prabski');
    await page.fill('#hubungkan input[name=username]', 'prabski');
    await page.locator('main h1').click(); // blur the fields; the card's h2 would close it
    await shot(lang, 'link-invite', page.locator('#hubungkan'));
    await submit('#hubungkan button[type=submit]');
    const admin = page;
    const pctx = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, locale });
    page = await pctx.newPage();
    page.on('dialog', d => d.accept());
    await post(B + '/login', { username: 'prabski', password: 'demo-password' });
    await go(`${B}/lang/${lang}?next=/`);
    await shot(lang, 'invite', page.locator('.invite'));
    await submit('.invite button.primary');
    await shot(lang, 'mine', page.locator('ul.cards'));
    const player = page;

    // Voting (RFC-010) while Prabski is linked: the admin's form, the
    // player's home page and vote, the admin's count, then the result.
    page = admin;
    await go(T + '/periods');
    await submit('.periodrow a strong');
    const seasonURL = page.url();
    await go(seasonURL + '/polls/new');
    const week = new Date(Date.now() + 7 * 864e5);
    const closes = `${week.getFullYear()}-${String(week.getMonth() + 1).padStart(2, '0')}-${String(week.getDate()).padStart(2, '0')}T21:00`;
    await page.fill('input[name=title]', lang === 'id' ? 'Pemain terbaik musim ini' : 'Player of the season');
    await page.fill('textarea[name=description]', lang === 'id' ? 'Pilih yang paling rajin datang dan mainnya bagus' : 'Pick the one who came most often and played well');
    await page.fill('input[name=closes_at]', closes);
    await page.check('input[name=scope][value=exclude]');
    await page.fill('[data-scope-pick] input[data-picker-input]', 'Si Lob');
    await page.press('[data-scope-pick] input[data-picker-input]', 'Enter');
    await page.locator('main h1, main h2').first().click();
    await shot(lang, 'poll-new', page.locator('main section.card'));
    await submit('form.pollform button[value=open]');
    const pollURL = page.url().split('?')[0];
    // Before anyone votes, so Kelola voting shows Belum memilih and the reminder.
    await go(pollURL);
    await shot(lang, 'poll-manage', page.locator('main section.card').last());
    page = player;
    await go(`${B}/`);
    await shot(lang, 'poll-home', page.locator('#voting'));
    await go(pollURL);
    await page.check('form.voteform label.att:has-text("Bahlul") input');
    await submit('form.voteform button[type=submit]');
    await shot(lang, 'poll-vote', page.locator('section.card.poll'));
    page = admin;
    await post(pollURL + '/status', { action: 'close' });
    await go(pollURL);
    await shot(lang, 'poll-result', page.locator('section.card:has(.pollresult)'));
    await go(pollURL + '/poster');
    await page.evaluate(() => document.fonts.ready);
    await page.waitForTimeout(500);
    await shot(lang, 'poll-poster', page.locator('#posterFrame'));
    await post(pollURL + '/delete', {});

    // Penghargaan (RFC-011): make three awards from the examples, show the
    // form with its preview and the menu page, then delete them again for
    // the shots that follow.
    const made = [];
    for (const ex of ['most_wins', 'most_present', 'best_day']) {
      await go(T + '/penghargaan/new?example=' + ex);
      await submit('form.awform button.btn.primary[type=submit]');
      made.push(new URL(page.url()).pathname);
    }
    await go(T + '/penghargaan/new?example=best_rate');
    await submit('form.awform button[name=preview]');
    await shot(lang, 'penghargaan-buat', page.locator('form.awform'));
    await go(T + '/penghargaan');
    await shot(lang, 'penghargaan', page.locator('main section.card.awards').first());
    for (const path of made) await post(B + path + '/delete', {});
    page = player;
    await pctx.close();
    // Unlink again, so the next language starts from the same state.
    page = admin;
    await go(T + '/players');
    const unlink = page.locator('form:has(input[name=action][value=unlink])');
    await post(B + await unlink.getAttribute('action'), { action: 'unlink' });

    // A second leaderboard (RFC-003): the settings card with the add form
    // filled in, and the switcher; then delete it again, like the link above.
    await post(T + '/boards', { name: lang === 'id' ? 'Badminton tunggal' : 'Badminton singles', template: 'badminton_singles' });
    await go(T + '/settings');
    await page.locator('#papan details.addboard').evaluate(d => d.open = true);
    await page.fill('#papan input[name=name][placeholder]:not([aria-label])', lang === 'id' ? 'Basket' : 'Basketball');
    await page.selectOption('#papan select[name=template]', 'team');
    await page.locator('#papan h2').click();
    await shot(lang, 'boards', page.locator('#papan'));
    await go(T);
    await shot(lang, 'switcher', page.locator('.tallyhead'));
    await go(T + '/settings');
    const second = page.locator('#papan ul.rows > li').nth(1).locator('form[action*="/boards/"]').first();
    await post(B + await second.getAttribute('action'), { action: 'delete' });
  }
  await browser.close();
  console.log('screenshots written to', OUT);
})().catch(e => { console.error(e); process.exit(1); });
