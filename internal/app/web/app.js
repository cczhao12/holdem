(() => {
  const $ = (s) => document.querySelector(s);
  const el = {
    conn: $('#conn'),
    statBlinds: $('#stat-blinds'),
    statHand: $('#stat-hand'),
    statAlive: $('#stat-alive'),
    statNext: $('#stat-next'),
    pot: $('#pot'),
    board: $('#board'),
    street: $('#street'),
    seats: $('#seats'),
    turninfo: $('#turninfo'),
    lobbybar: $('#lobbybar'),
    lobbybarInfo: $('#lobbybar-info'),
    actions: $('#actions'),
    raisebox: $('#raisebox'),
    spectate: $('#spectate'),
    btnCall: $('#btn-call'),
    btnRaise: $('#btn-raise'),
    slider: $('#raise-slider'),
    amount: $('#raise-amount'),
    log: $('#log'),
    chatlist: $('#chatlist'),
    chatform: $('#chatform'),
    chatinput: $('#chatinput'),
    lobby: $('#lobby'),
    nickname: $('#nickname'),
    seatpick: $('#seatpick'),
    lobbyHint: $('#lobby-hint'),
    result: $('#result'),
    resultTitle: $('#result-title'),
    resultSub: $('#result-sub'),
    toast: $('#toast'),
  };

  const SUITS = { s: '♠', h: '♥', d: '♦', c: '♣' };
  const STREET = {
    idle: '等待开始', preflop: '翻牌前', flop: '翻牌', turn: '转牌',
    river: '河牌', handover: '摊牌', over: '比赛结束',
  };

  let ws = null;
  let st = null;
  let mySeat = -1;
  let watched = false;
  let dismissed = false;
  let wasOver = false;
  let turnKey = '';
  let toastTimer = 0;
  let chatAtBottom = true;
  const sig = { seats: '', board: '', pick: '', log: '', chat: '' };

  function paint(node, html, key) {
    if (sig[key] === html) return;
    sig[key] = html;
    node.innerHTML = html;
  }

  const store = {
    get id() { return localStorage.getItem('poker_id') || ''; },
    set id(v) { localStorage.setItem('poker_id', v); },
    get name() { return localStorage.getItem('poker_name') || ''; },
    set name(v) { localStorage.setItem('poker_name', v); },
  };

  function esc(s) {
    return String(s == null ? '' : s).replace(/[&<>"']/g, (c) => (
      { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]
    ));
  }

  function fmt(n) {
    return Number(n || 0).toLocaleString('zh-CN');
  }

  function send(obj) {
    if (ws && ws.readyState === 1) ws.send(JSON.stringify(obj));
  }

  function toast(msg) {
    el.toast.textContent = msg;
    el.toast.classList.add('show');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => el.toast.classList.remove('show'), 2200);
  }

  function setConn(on) {
    el.conn.classList.toggle('on', on);
    el.conn.querySelector('span').textContent = on ? '已连接' : '重连中';
  }

  // ---------- 连接 ----------
  function connect() {
    const proto = location.protocol === 'https:' ? 'wss' : 'ws';
    ws = new WebSocket(`${proto}://${location.host}/ws`);
    ws.onopen = () => {
      setConn(true);
      send({ t: 'hello', id: store.id, name: store.name || el.nickname.value });
    };
    ws.onmessage = (e) => {
      let m;
      try { m = JSON.parse(e.data); } catch { return; }
      onMsg(m);
    };
    ws.onclose = () => {
      setConn(false);
      setTimeout(connect, 1200);
    };
    ws.onerror = () => { try { ws.close(); } catch { } };
  }

  function onMsg(m) {
    if (m.t === 'welcome') {
      store.id = m.id;
      store.name = m.name;
      if (!el.nickname.value) el.nickname.value = m.name;
      return;
    }
    if (m.t === 'err') { toast(m.msg); return; }
    if (m.t === 'state') {
      st = m;
      mySeat = m.mySeat;
      render(m);
    }
  }

  // ---------- 渲染 ----------
  function render(s) {
    el.statBlinds.textContent = s.started ? `${s.sb} / ${s.bb}` : '—';
    el.statHand.textContent = s.started ? s.handNo : '—';
    el.statAlive.textContent = s.started ? `${s.alive} 人` : '—';
    el.statNext.textContent = s.started && s.handsToLevel > 0 ? `${s.handsToLevel} 手` : (s.started ? '即将' : '—');

    el.pot.textContent = fmt(s.pot);
    el.street.textContent = STREET[s.phase] || '';

    renderBoard(s);
    renderSeats(s);
    renderActions(s);
    renderLog(s);
    renderChat(s);
    renderOverlay(s);
  }

  function cardHtml(code, cls) {
    if (!code) return `<div class="card slot ${cls || ''}"></div>`;
    const r = code[0];
    const su = code[1];
    const red = su === 'h' || su === 'd' ? 'red' : '';
    const rank = r === 'T' ? '10' : r;
    return `<div class="card ${red} ${cls || ''}"><b>${rank}</b><i>${SUITS[su] || ''}</i></div>`;
  }

  function renderBoard(s) {
    const cards = s.board || [];
    let html = '';
    for (let i = 0; i < 5; i++) {
      html += cards[i] ? cardHtml(cards[i]) : cardHtml(null);
    }
    paint(el.board, html, 'board');
  }

  function renderSeats(s) {
    const rot = mySeat >= 0 ? mySeat : 0;
    let html = '';
    for (let i = 0; i < s.seats.length; i++) {
      const p = s.seats[i];
      const pos = mySeat >= 0 ? (i - rot + 6) % 6 : i;
      const cls = [
        'seat', `pos-${pos}`,
        p.me ? 'me' : '',
        p.state === 'folded' ? 'folded' : '',
        p.state === 'out' ? 'out' : '',
        s.started && s.acting === p.seat && s.phase !== 'handover' && s.phase !== 'over' ? 'acting' : '',
        p.winner > 0 ? 'winner' : '',
      ].filter(Boolean).join(' ');

      let cards = '';
      if (p.cards && p.cards.length) {
        cards = p.cards.map((c) => cardHtml(c)).join('');
      } else if (s.started && (p.state === 'active' || p.state === 'allin') && p.seat !== mySeat) {
        cards = cardHtml(null, 'back') + cardHtml(null, 'back');
      }

      const showAct = p.action && s.phase !== 'handover' && s.phase !== 'over';
      const timer = p.me && s.acting === p.seat && s.left > 0
        ? `<div class="timer"><i style="width:${Math.max(0, Math.min(100, (s.left / Math.max(1, s.turnSeconds)) * 100))}%"></i></div>`
        : '';
      const isEmpty = !p.name;
      const nm = isEmpty ? '空位' : p.name;
      const ch = s.started
        ? `${fmt(p.chips)}${p.bet > 0 ? `<span class="betchip">${fmt(p.bet)}</span>` : ''}`
        : (isEmpty ? '—' : '已入座');

      html += `
        <div class="${cls}">
          <div class="cards">${cards}</div>
          <div class="plate">
            ${showAct ? `<div class="act show">${esc(p.action)}</div>` : ''}
            <div class="nm">${esc(nm)}${p.bot ? '<span class="badge">电脑</span>' : ''}${p.me ? '<span class="badge">你</span>' : ''}</div>
            <div class="ch">${ch}</div>
            ${s.started && p.winner > 0 ? `<div class="won">+${fmt(p.winner)}</div>` : ''}
            ${s.started && p.hand && (p.me || (s.showdown && s.showdown.length)) ? `<div class="handname">${esc(p.hand)}</div>` : ''}
          </div>
          <div class="dealer ${p.dealer ? 'show' : ''}">D</div>
          ${timer}
        </div>`;
    }
    paint(el.seats, html, 'seats');
  }

  function renderActions(s) {
    const over = s.phase === 'over';
    const running = s.started && mySeat >= 0;
    const myTurn = running && s.acting === mySeat && !over;

    el.lobbybar.classList.toggle('hidden', s.started || mySeat < 0);
    el.actions.classList.toggle('hidden', !running);
    el.raisebox.classList.toggle('hidden', !(myTurn && s.canRaise));

    const showSpectate = mySeat < 0 && (s.started || watched);
    el.spectate.classList.toggle('hidden', !showSpectate);
    if (showSpectate) {
      el.spectate.querySelector('span').textContent = s.started ? '比赛进行中，你正在旁观' : '你还没有入座';
      el.spectate.querySelector('button').classList.toggle('hidden', s.started);
    }

    if (!s.started) {
      if (mySeat >= 0) {
        el.lobbybarInfo.textContent = `已入座 ${s.humanTotal} 人 · 空位由电脑补齐`;
        el.turninfo.textContent = '准备好了就开始，电脑会坐满 6 人';
        el.turninfo.classList.remove('mine');
      } else {
        el.turninfo.textContent = '你还没有入座';
        el.turninfo.classList.remove('mine');
      }
      return;
    }

    if (over) {
      el.turninfo.textContent = `比赛结束 · ${s.winner} 获胜`;
      el.turninfo.classList.remove('mine');
    } else if (myTurn) {
      el.turninfo.textContent = s.left > 0 ? `轮到你行动 · ${s.left}s` : '轮到你行动';
      el.turninfo.classList.add('mine');
    } else if (s.phase === 'handover') {
      const won = (s.seats || []).filter((p) => p.winner > 0)
        .map((p) => `${p.name} +${fmt(p.winner)}`).join('、');
      el.turninfo.textContent = won ? `本手结束 · ${won}` : '本手结束，稍后开始下一手';
      el.turninfo.classList.remove('mine');
    } else if (s.acting >= 0 && s.seats[s.acting]) {
      el.turninfo.textContent = `等待 ${s.seats[s.acting].name} 行动`;
      el.turninfo.classList.remove('mine');
    } else {
      el.turninfo.textContent = '发牌中…';
      el.turninfo.classList.remove('mine');
    }

    if (!running) {
      el.turninfo.textContent = '你正在旁观本局';
      return;
    }

    $('.actions [data-act="fold"]').disabled = !myTurn;
    $('.actions [data-act="allin"]').disabled = !myTurn;
    el.btnCall.disabled = !myTurn;
    el.btnRaise.disabled = !(myTurn && s.canRaise);

    el.btnCall.textContent = myTurn
      ? (s.canCheck ? '过牌' : `跟注 ${fmt(s.callAmount)}`)
      : '过牌 / 跟注';

    if (myTurn && s.canRaise) {
      const key = `${s.handNo}:${s.acting}:${s.currentBet}:${s.minRaiseTo}`;
      if (key !== turnKey) {
        turnKey = key;
        setRaiseRange(s);
      }
    }
  }

  function setRaiseRange(s) {
    const min = Math.max(0, s.minRaiseTo || 0);
    const max = Math.max(min, s.maxRaiseTo || min);
    el.slider.min = min;
    el.slider.max = max;
    el.slider.step = s.bb || 1;
    el.slider.value = min;
    el.amount.value = min;
    el.amount.min = min;
    el.amount.max = max;
  }

  function renderLog(s) {
    const nearBottom = el.log.scrollHeight - el.log.scrollTop - el.log.clientHeight < 40;
    const html = (s.log || []).map((line) => {
      const hi = line.indexOf('——') === 0 || line.indexOf('比赛结束') === 0;
      return `<div class="row ${hi ? 'hi' : ''}">${esc(line)}</div>`;
    }).join('');
    paint(el.log, html, 'log');
    if (nearBottom) el.log.scrollTop = el.log.scrollHeight;
  }

  function renderChat(s) {
    const nearBottom = el.chatlist.scrollHeight - el.chatlist.scrollTop - el.chatlist.clientHeight < 40;
    const html = (s.chat || []).map((m) => `
      <div class="msg">
        <span class="who">${esc(m.name)}${m.spectator ? '<span class="sp"> 观战</span>' : ''}</span>
        <span class="txt">${esc(m.text)}</span>
      </div>`).join('');
    paint(el.chatlist, html, 'chat');
    if (nearBottom) el.chatlist.scrollTop = el.chatlist.scrollHeight;
  }

  function renderOverlay(s) {
    if (!s.started) {
      const showLobby = mySeat < 0 && !watched;
      el.lobby.classList.toggle('hidden', !showLobby);
      if (showLobby) renderSeatPick(s);
      dismissed = false;
      wasOver = false;
      el.result.classList.add('hidden');
      return;
    }
    el.lobby.classList.add('hidden');

    if (s.phase === 'over') {
      if (!wasOver) {
        wasOver = true;
        dismissed = false;
      }
      el.resultTitle.textContent = `${s.winner} 获胜`;
      el.resultSub.textContent = `共打了 ${s.handNo} 手 · 最终盲注 ${s.sb}/${s.bb}`;
      el.result.classList.toggle('hidden', dismissed);
    } else {
      el.result.classList.add('hidden');
      if (wasOver) { wasOver = false; dismissed = false; }
    }
  }

  function renderSeatPick(s) {
    const html = s.seats.map((p) => {
      const taken = p.state !== 'empty';
      return `<button data-seat="${p.seat}" ${taken ? 'disabled' : ''}>${p.seat + 1} 号 · ${taken ? esc(p.name) : '空位'}</button>`;
    }).join('');
    paint(el.seatpick, html, 'pick');
  }

  // ---------- 交互 ----------
  el.seatpick.addEventListener('click', (e) => {
    const btn = e.target.closest('button[data-seat]');
    if (!btn || btn.disabled) return;
    const name = el.nickname.value.trim();
    if (name) {
      store.name = name;
      send({ t: 'hello', id: store.id, name });
    }
    send({ t: 'sit', seat: Number(btn.dataset.seat) });
    watched = false;
  });

  $('#btn-watch').addEventListener('click', () => {
    watched = true;
    el.lobby.classList.add('hidden');
  });

  $('#btn-opensit').addEventListener('click', () => {
    if (st && st.started) return;
    watched = false;
    el.lobby.classList.remove('hidden');
  });

  $('#btn-sit').addEventListener('click', () => {
    el.lobbyHint.textContent = '点上面的空位坐下。';
  });

  $('#btn-start').addEventListener('click', () => send({ t: 'start' }));

  $('#btn-leave').addEventListener('click', () => {
    send({ t: 'stand' });
    watched = false;
  });

  $('#btn-close-result').addEventListener('click', () => {
    dismissed = true;
    el.result.classList.add('hidden');
  });

  $('#btn-restart').addEventListener('click', () => {
    dismissed = true;
    el.result.classList.add('hidden');
    send({ t: 'restart' });
  });

  el.actions.addEventListener('click', (e) => {
    const btn = e.target.closest('button[data-act]');
    if (!btn || btn.disabled) return;
    const act = btn.dataset.act;
    if (act === 'raise') {
      const amt = Number(el.amount.value);
      if (!Number.isFinite(amt)) return toast('请输入加注额');
      send({ t: 'act', action: 'raise', amount: amt });
    } else if (act === 'call') {
      send({ t: 'act', action: st && st.canCheck ? 'check' : 'call' });
    } else {
      send({ t: 'act', action: act });
    }
  });

  el.slider.addEventListener('input', () => {
    el.amount.value = el.slider.value;
  });

  el.amount.addEventListener('input', () => {
    let v = Number(el.amount.value);
    if (!Number.isFinite(v)) return;
    if (st) {
      v = Math.max(st.minRaiseTo, Math.min(st.maxRaiseTo, v));
    }
    el.slider.value = v;
  });

  document.querySelectorAll('.quick button').forEach((b) => {
    b.addEventListener('click', () => {
      if (!st) return;
      const q = Number(b.dataset.q);
      let to = Math.round((st.currentBet + st.pot * q) / (st.bb || 1)) * (st.bb || 1);
      to = Math.max(st.minRaiseTo, Math.min(st.maxRaiseTo, to));
      el.amount.value = to;
      el.slider.value = to;
    });
  });

  document.querySelectorAll('.tab').forEach((t) => {
    t.addEventListener('click', () => {
      document.querySelectorAll('.tab').forEach((x) => x.classList.toggle('active', x === t));
      const isChat = t.dataset.tab === 'chat';
      el.log.classList.toggle('hidden', isChat);
      el.chatlist.classList.toggle('hidden', !isChat);
      el.chatform.classList.toggle('hidden', !isChat);
      if (isChat) el.chatlist.scrollTop = el.chatlist.scrollHeight;
    });
  });

  el.chatform.addEventListener('submit', (e) => {
    e.preventDefault();
    const text = el.chatinput.value.trim();
    if (!text) return;
    send({ t: 'chat', text });
    el.chatinput.value = '';
  });

  el.nickname.value = store.name;
  el.nickname.addEventListener('focus', () => el.nickname.select());

  document.addEventListener('keydown', (e) => {
    const tag = (e.target.tagName || '').toLowerCase();
    if (tag === 'input' || tag === 'textarea') return;
    if (!st || !st.started || st.acting !== mySeat) return;
    const k = e.key.toLowerCase();
    if (k === 'f') { e.preventDefault(); send({ t: 'act', action: 'fold' }); }
    if (k === 'c' || e.key === ' ') {
      e.preventDefault();
      send({ t: 'act', action: st.canCheck ? 'check' : 'call' });
    }
    if (k === 'r' && st.canRaise) {
      e.preventDefault();
      send({ t: 'act', action: 'raise', amount: Number(el.amount.value) });
    }
  });

  connect();
})();
