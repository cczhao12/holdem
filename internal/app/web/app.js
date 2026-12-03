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
    bubbles: $('#bubbles'),
    turninfo: $('#turninfo'),
    lobbybar: $('#lobbybar'),
    lobbybarInfo: $('#lobbybar-info'),
    actions: $('#actions'),
    actionbar: $('#actionbar'),
    raisepanel: $('#raisepanel'),
    awaybar: $('#awaybar'),
    revealbar: $('#revealbar'),
    btnReveal: $('#btn-reveal'),
    btnAway: $('#btn-away'),
    btnBack: $('#btn-back'),
    btnQuit: $('#btn-quit'),
    overbar: $('#overbar'),
    btnRaiseConfirm: $('#btn-raise-confirm'),
    btnRaiseCancel: $('#btn-raise-cancel'),
    stepUp: $('#step-up'),
    stepDown: $('#step-down'),
    spectate: $('#spectate'),
    btnCall: $('#btn-call'),
    btnRaise: $('#btn-raise'),
    amount: $('#raise-amount'),
    log: $('#log'),
    chatlist: $('#chatlist'),
    chatform: $('#chatform'),
    chatinput: $('#chatinput'),
    btnPhrases: $('#btn-phrases'),
    phrases: $('#phrases'),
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
  let selectedSeat = -1;
  let raiseOpen = false;
  let chatAtBottom = true;
  const sig = { seats: '', board: '', pick: '', log: '', chat: '', bubbles: '' };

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

  const hadName = !!store.name;

  const NAME_POOL = [
    '梭哈小王子', '只会跟注', '河牌杀手', '铁头娃', '慢打大师',
    '弃牌机器', '全下狂魔', '佛系玩家', '牌桌老六', '不服就干',
    '冷静的鱼', '闷声发财', '一缺三', '今晚吃鱼', '葫芦侠',
    '三条腿的猫', '同花顺子', '老张头', '碰碰胡', '深水炸弹',
    '摸鱼选手', '牌品即人品', '来都来了', '就差一张',
  ];

  function pickName() {
    const cur = el.nickname.value;
    const pool = NAME_POOL.filter((n) => n !== cur);
    return pool[Math.floor(Math.random() * pool.length)] || NAME_POOL[0];
  }

  const PHRASES = [
    '这把我跟了', '不好意思，全下了', '你诈我？', '牌不错，可惜我更好',
    '手气来了挡不住', '稳住，别慌', '这把弃了，下把再说', '你这也太凶了',
    '让我想想…', '今天手气不行', '承让承让', '河牌救我',
    '打得好', '敢跟吗？', '我这牌也敢跟？', '再来一局',
  ];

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
      if (!hadName) {
        const n = pickName();
        store.name = n;
        el.nickname.value = n;
      } else {
        store.name = m.name;
        if (!el.nickname.value) el.nickname.value = m.name;
      }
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
    renderBubbles(s);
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
            <div class="nm">${esc(nm)}${p.bot ? '<span class="badge">电脑</span>' : ''}${p.away ? '<span class="badge">托管</span>' : ''}${p.me ? '<span class="badge">你</span>' : ''}</div>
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
    const away = running && s.meAway;
    const myTurn = running && s.acting === mySeat && !over && !away;
    const meView = running && s.seats ? s.seats[mySeat] : null;
    const canReveal = !!(running && !away && s.phase === 'handover' &&
      meView && meView.winner > 0 && !meView.shown);

    if (!myTurn && raiseOpen) raiseOpen = false;

    el.lobbybar.classList.toggle('hidden', s.started || mySeat < 0);
    el.actions.classList.toggle('hidden', !running || away || over || canReveal);
    el.revealbar.classList.toggle('hidden', !canReveal);
    el.awaybar.classList.toggle('hidden', !away || over);
    el.overbar.classList.toggle('hidden', !(running && over));
    el.btnAway.classList.toggle('hidden', !running || away || over);
    el.raisepanel.classList.toggle('hidden', !(myTurn && raiseOpen && s.canRaise));

    const showSpectate = mySeat < 0 && (s.started || watched);
    el.spectate.classList.toggle('hidden', !showSpectate);
    if (showSpectate) {
      el.spectate.querySelector('span').textContent = s.started ? '比赛进行中，你正在旁观' : '你还没有入座';
      el.spectate.querySelector('button').classList.toggle('hidden', s.started);
    }

    if (!s.started) {
      if (mySeat >= 0) {
        const waitingOthers = (s.seats || [])
          .filter((p) => p.state === 'seated' && !p.ready && p.seat !== mySeat)
          .map((p) => p.name);
        el.lobbybarInfo.textContent = `已准备 ${s.readyCount}/${s.seatedCount} 人 · 空位由电脑补齐`;
        if (s.meReady) {
          el.turninfo.textContent = waitingOthers.length
            ? `已准备，等待 ${waitingOthers.join('、')} 准备`
            : '全员已准备，正在开局…';
        } else {
          el.turninfo.textContent = `已准备 ${s.readyCount}/${s.seatedCount} 人，点「准备」参赛`;
        }
        $('#btn-start').textContent = s.meReady ? '取消准备' : '准备';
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
    } else if (away) {
      el.turninfo.textContent = '已托管 · 电脑替你行动';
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
        if (!raiseOpen) setRaise(s.minRaiseTo);
      }
    }
    if (myTurn && raiseOpen) updateRaiseConfirm();
  }

  function clampRaise(v) {
    if (!st) return 0;
    v = Math.round(Number(v) || 0);
    return Math.max(st.minRaiseTo, Math.min(st.maxRaiseTo, v));
  }

  function setRaise(v) {
    const val = clampRaise(v);
    el.amount.value = val;
    updateRaiseConfirm();
  }

  function updateRaiseConfirm() {
    const val = clampRaise(el.amount.value);
    el.btnRaiseConfirm.textContent = `加注到 ${fmt(val)}`;
    el.btnRaiseConfirm.dataset.amount = String(val);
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

  // 气泡单独一层渲染，不跟着座位一起刷新，避免每秒重绘导致闪烁
  function renderBubbles(s) {
    const rot = mySeat >= 0 ? mySeat : 0;
    let html = '';
    for (const p of s.seats) {
      if (!p.bubble) continue;
      const pos = mySeat >= 0 ? (p.seat - rot + 6) % 6 : p.seat;
      html += `<div class="bubblewrap pos-${pos}"><div class="bubble"><b>${esc(p.name)}</b><span>${esc(p.bubble)}</span></div></div>`;
    }
    paint(el.bubbles, html, 'bubbles');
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
      if (taken && p.seat === selectedSeat) selectedSeat = -1;
      const sel = !taken && p.seat === selectedSeat;
      return `<button data-seat="${p.seat}" class="${sel ? 'selected' : ''}" ${taken ? 'disabled' : ''}>${p.seat + 1} 号 · ${taken ? esc(p.name) + (p.ready ? ' ✓' : '') : '空位'}</button>`;
    }).join('');
    paint(el.seatpick, html, 'pick');
    updateSitBtn();
  }

  function updateSitBtn() {
    const btn = $('#btn-sit');
    if (!btn) return;
    btn.disabled = selectedSeat < 0;
    btn.textContent = selectedSeat >= 0 ? `坐在 ${selectedSeat + 1} 号` : '先选一个空位';
  }

  // ---------- 交互 ----------
  function sitDown(seat) {
    const name = el.nickname.value.trim();
    if (name) {
      store.name = name;
      send({ t: 'hello', id: store.id, name });
    }
    send({ t: 'sit', seat });
    watched = false;
    selectedSeat = -1;
  }

  el.seatpick.addEventListener('click', (e) => {
    const btn = e.target.closest('button[data-seat]');
    if (!btn || btn.disabled) return;
    selectedSeat = Number(btn.dataset.seat);
    if (st) renderSeatPick(st);
    el.lobbyHint.textContent = `已选中 ${selectedSeat + 1} 号位，点下面「坐在 ${selectedSeat + 1} 号」确认。`;
  });

  el.seatpick.addEventListener('dblclick', (e) => {
    const btn = e.target.closest('button[data-seat]');
    if (!btn || btn.disabled) return;
    sitDown(Number(btn.dataset.seat));
  });

  $('#btn-watch').addEventListener('click', () => {
    watched = true;
    el.lobby.classList.add('hidden');
  });

  $('#btn-randomname').addEventListener('click', () => {
    const n = pickName();
    el.nickname.value = n;
    store.name = n;
    el.lobbyHint.textContent = `就叫「${n}」，不满意再摇一次。`;
  });

  $('#btn-opensit').addEventListener('click', () => {
    if (st && st.started) return;
    watched = false;
    el.lobby.classList.remove('hidden');
    if (st) renderSeatPick(st);
  });

  $('#btn-sit').addEventListener('click', () => {
    if (selectedSeat < 0) {
      el.lobbyHint.textContent = '先点上面一个空位，再点这里确认。';
      return;
    }
    sitDown(selectedSeat);
  });

  $('#btn-start').addEventListener('click', () => send({ t: 'start' }));

  $('#btn-leave').addEventListener('click', () => {
    send({ t: 'stand' });
    watched = false;
  });

  el.btnAway.addEventListener('click', () => {
    send({ t: 'away' });
    closeRaise();
    toast('已交给电脑托管，随时可以回来');
  });

  el.btnBack.addEventListener('click', () => send({ t: 'back' }));

  el.btnReveal.addEventListener('click', () => {
    send({ t: 'reveal' });
    el.revealbar.classList.add('hidden');
  });

  // 站起来是终局操作，点两下才生效
  let quitArmedUntil = 0;
  let quitTimer = 0;
  el.btnQuit.addEventListener('click', () => {
    const now = Date.now();
    if (now < quitArmedUntil) {
      clearTimeout(quitTimer);
      quitArmedUntil = 0;
      el.btnQuit.textContent = '站起来';
      send({ t: 'quit' });
      return;
    }
    quitArmedUntil = now + 4000;
    el.btnQuit.textContent = '确定退出？';
    clearTimeout(quitTimer);
    quitTimer = setTimeout(() => {
      quitArmedUntil = 0;
      el.btnQuit.textContent = '站起来';
    }, 4000);
  });

  $('#btn-close-result').addEventListener('click', () => {
    dismissed = true;
    el.result.classList.add('hidden');
  });

  $('#btn-result-leave').addEventListener('click', () => {
    dismissed = true;
    el.result.classList.add('hidden');
    send({ t: 'quit' });
  });

  $('#btn-restart').addEventListener('click', () => {
    dismissed = true;
    el.result.classList.add('hidden');
    send({ t: 'restart' });
  });

  $('#btn-again').addEventListener('click', () => send({ t: 'restart' }));
  $('#btn-exit').addEventListener('click', () => send({ t: 'quit' }));

  function openRaise() {
    if (!st || !st.canRaise) return;
    raiseOpen = true;
    setRaise(st.minRaiseTo);
    el.raisepanel.classList.remove('hidden');
  }

  function closeRaise() {
    raiseOpen = false;
    el.raisepanel.classList.add('hidden');
  }

  el.actions.addEventListener('click', (e) => {
    const btn = e.target.closest('button[data-act]');
    if (!btn || btn.disabled) return;
    const act = btn.dataset.act;
    if (act === 'raise') {
      if (raiseOpen) closeRaise();
      else openRaise();
      return;
    }
    if (act === 'call') {
      send({ t: 'act', action: st && st.canCheck ? 'check' : 'call' });
    } else {
      send({ t: 'act', action: act });
    }
  });

  el.btnRaiseConfirm.addEventListener('click', () => {
    const amt = clampRaise(el.amount.value);
    send({ t: 'act', action: 'raise', amount: amt });
    closeRaise();
  });

  el.btnRaiseCancel.addEventListener('click', closeRaise);

  el.amount.addEventListener('input', updateRaiseConfirm);
  el.amount.addEventListener('blur', () => setRaise(el.amount.value));
  el.amount.addEventListener('keydown', (e) => {
    if (e.key === 'Enter') {
      e.preventDefault();
      el.btnRaiseConfirm.click();
    }
  });

  document.querySelectorAll('.raisepanel .quick button').forEach((b) => {
    b.addEventListener('click', () => {
      if (!st) return;
      const q = b.dataset.q;
      if (q === 'min') return setRaise(st.minRaiseTo);
      if (q === 'allin') return setRaise(st.maxRaiseTo);
      const frac = Number(q);
      let to = Math.round((st.currentBet + st.pot * frac) / (st.bb || 1)) * (st.bb || 1);
      setRaise(to);
    });
  });

  function bindStep(btn, dir) {
    let holdT = 0;
    let repeatT = 0;
    const step = () => setRaise(Number(el.amount.value) + dir * (st ? st.bb : 1));
    const stop = () => {
      clearTimeout(holdT);
      clearInterval(repeatT);
      holdT = 0;
      repeatT = 0;
    };
    btn.addEventListener('pointerdown', (e) => {
      e.preventDefault();
      step();
      holdT = setTimeout(() => { repeatT = setInterval(step, 110); }, 380);
    });
    btn.addEventListener('pointerup', stop);
    btn.addEventListener('pointerleave', stop);
    btn.addEventListener('pointercancel', stop);
  }

  bindStep(el.stepUp, 1);
  bindStep(el.stepDown, -1);

  document.querySelectorAll('.tab').forEach((t) => {
    t.addEventListener('click', () => {
      document.querySelectorAll('.tab').forEach((x) => x.classList.toggle('active', x === t));
      const isChat = t.dataset.tab === 'chat';
      el.log.classList.toggle('hidden', isChat);
      el.chatlist.classList.toggle('hidden', !isChat);
      el.chatform.classList.toggle('hidden', !isChat);
      if (!isChat) el.phrases.classList.add('hidden');
      if (isChat) el.chatlist.scrollTop = el.chatlist.scrollHeight;
    });
  });

  el.chatform.addEventListener('submit', (e) => {
    e.preventDefault();
    const text = el.chatinput.value.trim();
    if (!text) return;
    send({ t: 'chat', text });
    el.chatinput.value = '';
    el.phrases.classList.add('hidden');
  });

  el.phrases.innerHTML = PHRASES
    .map((p, i) => `<button type="button" data-i="${i}">${esc(p)}</button>`)
    .join('');

  el.btnPhrases.addEventListener('click', (e) => {
    e.preventDefault();
    el.phrases.classList.toggle('hidden');
  });

  el.phrases.addEventListener('click', (e) => {
    const b = e.target.closest('button[data-i]');
    if (!b) return;
    send({ t: 'chat', text: PHRASES[Number(b.dataset.i)] });
    el.phrases.classList.add('hidden');
  });

  el.nickname.value = store.name;
  el.nickname.addEventListener('focus', () => el.nickname.select());
  updateSitBtn();

  document.addEventListener('keydown', (e) => {
    const tag = (e.target.tagName || '').toLowerCase();
    if (tag === 'input' || tag === 'textarea') return;
    if (e.key === 'Escape' && raiseOpen) {
      closeRaise();
      return;
    }
    if (!st || !st.started || st.acting !== mySeat) return;
    const k = e.key.toLowerCase();
    if (k === 'f') { e.preventDefault(); send({ t: 'act', action: 'fold' }); }
    if (k === 'c' || e.key === ' ') {
      e.preventDefault();
      send({ t: 'act', action: st.canCheck ? 'check' : 'call' });
    }
    if (k === 'r' && st.canRaise) {
      e.preventDefault();
      if (raiseOpen) closeRaise();
      else openRaise();
    }
  });

  connect();
})();
