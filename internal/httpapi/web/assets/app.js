(() => {
  "use strict";

  const STORAGE_KEYS = {
    playerId: "roomup.playerId",
    playerName: "roomup.playerName",
    activeRoom: "roomup.activeRoom",
  };

  const POLL_INTERVAL_MS = 3000;
  const HEALTH_INTERVAL_MS = 15000;
  const PLAYER_ID_PATTERN = /^[A-Za-z0-9_-]{1,64}$/;

  const state = {
    playerId: getOrCreatePlayerId(),
    playerName: "",
    room: null,
    busy: false,
    syncing: false,
    pollTimer: null,
    toastTimer: null,
  };

  const el = {};

  document.addEventListener("DOMContentLoaded", init);

  function init() {
    cacheElements();
    hydrateInitialState();
    bindEvents();
    setupCapacityPicker();
    setServerState("checking");

    void checkHealth();
    window.setInterval(() => void checkHealth(), HEALTH_INTERVAL_MS);
    window.addEventListener("online", () => void checkHealth());
    window.addEventListener("offline", () => setServerState("offline"));

    document.addEventListener("visibilitychange", () => {
      if (document.visibilityState === "visible" && state.room) {
        void syncRoom();
        void checkHealth();
      }
    });

    void restoreSession();
  }

  function cacheElements() {
    const ids = [
      "serverPill",
      "serverLabel",
      "landingView",
      "roomView",
      "createForm",
      "createName",
      "roomName",
      "maxPlayers",
      "capacityPicker",
      "createBtn",
      "joinForm",
      "joinName",
      "roomCode",
      "joinBtn",
      "crumbRoom",
      "roomTitle",
      "roomCodeShort",
      "copyCodeInline",
      "roomStatus",
      "fullBadge",
      "roomHint",
      "capacityCard",
      "capacityRing",
      "playerCount",
      "maxPlayersLabel",
      "maxPlayersCopy",
      "memberCount",
      "playerList",
      "waitingNote",
      "waitingText",
      "roomCodeFull",
      "copyCode",
      "copyLink",
      "myAvatar",
      "myName",
      "myRole",
      "leaveRoom",
      "toast",
      "playerRowTemplate",
    ];

    for (const id of ids) {
      el[id] = document.getElementById(id);
    }
  }

  function hydrateInitialState() {
    const savedName = storageGet(STORAGE_KEYS.playerName) || "";
    setPlayerName(savedName);

    const queryRoom = getRoomIdFromUrl();
    if (queryRoom) {
      el.roomCode.value = queryRoom;
    }
  }

  function bindEvents() {
    el.createForm.addEventListener("submit", handleCreate);
    el.joinForm.addEventListener("submit", handleJoin);

    for (const input of [el.createName, el.joinName]) {
      input.addEventListener("input", () => {
        const other = input === el.createName ? el.joinName : el.createName;
        other.value = input.value;
      });
      input.addEventListener("change", () => {
        const value = input.value.trim();
        if (value) {
          state.playerName = value;
          storageSet(STORAGE_KEYS.playerName, value);
        }
      });
    }

    el.copyCode.addEventListener("click", copyRoomCode);
    el.copyCodeInline.addEventListener("click", copyRoomCode);
    el.copyLink.addEventListener("click", copyInviteLink);
    el.leaveRoom.addEventListener("click", handleLeave);
  }

  function setupCapacityPicker() {
    el.capacityPicker.addEventListener("click", (event) => {
      const button = event.target.closest("button[data-capacity]");
      if (!button) {
        return;
      }

      for (const item of el.capacityPicker.querySelectorAll("button[data-capacity]")) {
        const active = item === button;
        item.classList.toggle("is-active", active);
        item.setAttribute("aria-pressed", String(active));
      }
      el.maxPlayers.value = button.dataset.capacity;
    });
  }

  async function handleCreate(event) {
    event.preventDefault();
    if (state.busy) {
      return;
    }

    const playerName = el.createName.value.trim();
    const roomName = el.roomName.value.trim();
    const maxPlayers = Number(el.maxPlayers.value);

    if (!playerName) {
      showToast("先给自己起个昵称吧。", "error");
      el.createName.focus();
      return;
    }
    if (!roomName) {
      showToast("房间名称不能为空。", "error");
      el.roomName.focus();
      return;
    }
    if (!Number.isInteger(maxPlayers) || maxPlayers < 2 || maxPlayers > 8) {
      showToast("人数上限需要在 2 到 8 之间。", "error");
      return;
    }

    setPlayerName(playerName);

    await withBusy(el.createBtn, "创建中…", async () => {
      const data = await apiRequest("/api/v1/rooms", {
        method: "POST",
        body: JSON.stringify({
          name: roomName,
          maxPlayers,
          ownerId: state.playerId,
          ownerName: playerName,
        }),
      });
      enterRoom(data.room);
      showToast("房间已创建，把房间码发给队友吧。", "success");
    });
  }

  async function handleJoin(event) {
    event.preventDefault();
    if (state.busy) {
      return;
    }

    const playerName = el.joinName.value.trim();
    const roomId = normalizeRoomId(el.roomCode.value);

    if (!playerName) {
      showToast("先给自己起个昵称吧。", "error");
      el.joinName.focus();
      return;
    }
    if (!roomId) {
      showToast("请输入房间码或邀请链接。", "error");
      el.roomCode.focus();
      return;
    }

    setPlayerName(playerName);

    await withBusy(el.joinBtn, "加入中…", async () => {
      try {
        const data = await apiRequest(`/api/v1/rooms/${encodeURIComponent(roomId)}/join`, {
          method: "POST",
          body: JSON.stringify({
            playerId: state.playerId,
            playerName,
          }),
        });
        enterRoom(data.room);
        showToast("加入成功，等房主开局吧。", "success");
      } catch (error) {
        // Refreshing or opening a second tab can leave a stale page while the
        // player is already a member. Restore that room instead of erroring.
        if (error.code === "PLAYER_ALREADY_JOINED") {
          const room = await fetchRoom(roomId);
          if (roomHasPlayer(room, state.playerId)) {
            enterRoom(room);
            showToast("你已经在这个房间里，已为你恢复。", "success");
            return;
          }
        }
        throw error;
      }
    });
  }

  async function handleLeave() {
    if (state.busy || !state.room) {
      return;
    }

    const roomId = state.room.id;
    await withBusy(el.leaveRoom, "退出中…", async () => {
      try {
        const data = await apiRequest(`/api/v1/rooms/${encodeURIComponent(roomId)}/leave`, {
          method: "POST",
          body: JSON.stringify({ playerId: state.playerId }),
        });
        resetToLanding();
        showToast(data.dissolved ? "已退出，房间已解散。" : "已退出房间。", "success");
      } catch (error) {
        if (error.code === "PLAYER_NOT_IN_ROOM" || error.code === "ROOM_NOT_FOUND") {
          resetToLanding();
          showToast("你已不在这个房间。", "info");
          return;
        }
        throw error;
      }
    });
  }

  function enterRoom(room) {
    if (!room || !room.id) {
      showToast("房间数据异常，请刷新重试。", "error");
      return;
    }

    state.room = room;
    el.landingView.hidden = true;
    el.roomView.hidden = false;
    storageSet(STORAGE_KEYS.activeRoom, room.id);
    updateRoomURL(room.id);
    renderRoom(room);
    startPolling();
    window.scrollTo({ top: 0, behavior: "smooth" });
  }

  function resetToLanding() {
    stopPolling();
    state.room = null;
    storageRemove(STORAGE_KEYS.activeRoom);

    el.roomView.hidden = true;
    el.landingView.hidden = false;
    el.playerList.replaceChildren();
    document.title = "RoomUp · 游戏房间控制台";

    const url = new URL(window.location.href);
    url.searchParams.delete("room");
    const search = url.searchParams.toString();
    window.history.replaceState({}, "", url.pathname + (search ? `?${search}` : ""));
  }

  function renderRoom(room) {
    const players = Array.isArray(room.players) ? room.players : [];
    const count = players.length;
    const maxPlayers = room.maxPlayers || 1;
    const isFull = count >= maxPlayers;
    const me = players.find((player) => player.id === state.playerId);
    const percent = Math.max(0, Math.min(100, (count / maxPlayers) * 100));

    el.roomTitle.textContent = room.name || "未命名房间";
    el.crumbRoom.textContent = room.name || "房间";
    el.roomCodeShort.textContent = shortRoomCode(room.id);
    el.roomCodeShort.title = room.id;
    el.roomCodeFull.textContent = room.id;
    el.roomCodeFull.title = room.id;
    el.roomStatus.textContent = room.status === "waiting" ? "等待中" : room.status || "进行中";
    el.fullBadge.hidden = !isFull;
    el.roomHint.textContent = isFull
      ? "房间已满，可以准备开局了。"
      : "把房间码发给朋友，等他们加入。";
    el.playerCount.textContent = String(count);
    el.maxPlayersLabel.textContent = String(maxPlayers);
    el.maxPlayersCopy.textContent = String(maxPlayers);
    el.memberCount.textContent = `${count} / ${maxPlayers}`;
    el.capacityRing.style.setProperty("--pct", percent.toFixed(2));
    el.capacityCard.classList.toggle("is-full", isFull);

    if (isFull) {
      el.waitingText.textContent = "房间已满，等待房主开局。";
    } else {
      el.waitingText.textContent = `还差 ${maxPlayers - count} 位玩家，分享房间码邀请队友。`;
    }

    renderPlayers(room, players);

    if (me) {
      state.playerName = me.name;
      el.myName.textContent = me.name;
      el.myRole.textContent = room.ownerId === me.id ? "房主" : "玩家";
      paintAvatar(el.myAvatar, me.name, me.id);
    } else {
      el.myName.textContent = state.playerName || "玩家";
      el.myRole.textContent = "已离开";
    }

    document.title = `${room.name || "房间"} · RoomUp`;
  }

  function renderPlayers(room, players) {
    const fragment = document.createDocumentFragment();

    for (const player of players) {
      const row = el.playerRowTemplate.content.firstElementChild.cloneNode(true);
      const avatar = row.querySelector("[data-avatar]");
      const name = row.querySelector("[data-player-name]");
      const joined = row.querySelector("[data-player-joined]");
      const ownerBadge = row.querySelector("[data-owner]");
      const youBadge = row.querySelector("[data-you]");

      row.classList.toggle("is-me", player.id === state.playerId);
      paintAvatar(avatar, player.name, player.id);
      name.textContent = player.name;
      joined.textContent = joinedLabel(player.joinedAt);
      ownerBadge.hidden = player.id !== room.ownerId;
      youBadge.hidden = player.id !== state.playerId;

      fragment.appendChild(row);
    }

    el.playerList.replaceChildren(fragment);
  }

  async function syncRoom() {
    if (!state.room || state.busy || state.syncing) {
      return;
    }

    const roomId = state.room.id;
    state.syncing = true;

    try {
      const room = await fetchRoom(roomId);
      if (!state.room || state.room.id !== roomId) {
        return;
      }
      if (!roomHasPlayer(room, state.playerId)) {
        resetToLanding();
        showToast("你已不在这个房间。", "info");
        return;
      }
      state.room = room;
      renderRoom(room);
    } catch (error) {
      if (!state.room || state.room.id !== roomId) {
        return;
      }
      if (error.code === "ROOM_NOT_FOUND") {
        resetToLanding();
        showToast("房间已解散。", "info");
      } else if (error.code === "NETWORK") {
        setServerState("offline");
      }
    } finally {
      state.syncing = false;
    }
  }

  function startPolling() {
    stopPolling();
    state.pollTimer = window.setInterval(() => void syncRoom(), POLL_INTERVAL_MS);
  }

  function stopPolling() {
    if (state.pollTimer !== null) {
      window.clearInterval(state.pollTimer);
      state.pollTimer = null;
    }
  }

  async function restoreSession() {
    const queryRoom = getRoomIdFromUrl();
    const storedRoom = storageGet(STORAGE_KEYS.activeRoom);

    // A shared link for another room takes priority over the last room in this
    // browser. Prefill the code and let the player choose to join.
    if (queryRoom && storedRoom && queryRoom !== storedRoom) {
      el.roomCode.value = queryRoom;
      return;
    }

    const roomId = queryRoom || storedRoom;
    if (!roomId) {
      return;
    }

    try {
      const room = await fetchRoom(roomId);
      if (!roomHasPlayer(room, state.playerId)) {
        storageRemove(STORAGE_KEYS.activeRoom);
        if (queryRoom) {
          el.roomCode.value = queryRoom;
        }
        return;
      }
      enterRoom(room);
    } catch (error) {
      if (error.code === "ROOM_NOT_FOUND") {
        storageRemove(STORAGE_KEYS.activeRoom);
      }
      if (queryRoom) {
        el.roomCode.value = queryRoom;
      }
    }
  }

  async function fetchRoom(roomId) {
    const data = await apiRequest(`/api/v1/rooms/${encodeURIComponent(roomId)}`);
    return data.room;
  }

  async function checkHealth() {
    try {
      await apiRequest("/healthz");
      setServerState("online");
    } catch {
      setServerState("offline");
    }
  }

  function setServerState(status) {
    const labels = {
      checking: "连接中",
      online: "服务在线",
      offline: "服务离线",
    };
    el.serverPill.dataset.state = status;
    el.serverLabel.textContent = labels[status] || status;
  }

  async function apiRequest(path, options = {}) {
    const headers = { ...(options.headers || {}) };
    if (options.body && !headers["Content-Type"]) {
      headers["Content-Type"] = "application/json";
    }

    const controller = new AbortController();
    const timeout = window.setTimeout(() => controller.abort(), 8000);

    let response;
    try {
      response = await fetch(path, {
        ...options,
        headers,
        signal: controller.signal,
        cache: "no-store",
      });
    } catch (error) {
      const networkError = new Error(
        error.name === "AbortError"
          ? "请求超时，请确认服务仍在运行。"
          : "无法连接服务，请确认服务已启动。",
      );
      networkError.code = "NETWORK";
      throw networkError;
    } finally {
      window.clearTimeout(timeout);
    }

    const text = await response.text();
    let payload = null;
    if (text) {
      try {
        payload = JSON.parse(text);
      } catch {
        payload = null;
      }
    }

    if (!response.ok) {
      const error = new Error(payload?.error?.message || `请求失败（HTTP ${response.status}）`);
      error.code = payload?.error?.code || "HTTP_ERROR";
      error.status = response.status;
      throw error;
    }

    return payload;
  }

  async function withBusy(button, loadingLabel, action) {
    if (state.busy) {
      return;
    }

    const label = button.querySelector("[data-label]");
    const originalLabel = label ? label.textContent : "";

    state.busy = true;
    button.disabled = true;
    button.classList.add("is-loading");
    if (label) {
      label.textContent = loadingLabel;
    }

    try {
      await action();
    } catch (error) {
      showToast(friendlyError(error), "error");
      if (error.code === "NETWORK") {
        setServerState("offline");
      }
    } finally {
      state.busy = false;
      button.disabled = false;
      button.classList.remove("is-loading");
      if (label) {
        label.textContent = originalLabel;
      }
    }
  }

  function friendlyError(error) {
    const messages = {
      ROOM_FULL: "房间已满，换一个房间试试。",
      ROOM_NOT_FOUND: "房间不存在或已经解散。",
      PLAYER_ALREADY_JOINED: "这个玩家已经在房间里了。",
      PLAYER_NOT_IN_ROOM: "你已不在这个房间。",
      INVALID_REQUEST: "输入有误，请检查昵称、房间名称或人数上限。",
      INTERNAL_ERROR: "服务内部错误，请稍后重试。",
      NETWORK: "无法连接服务，请确认服务已启动。",
    };
    return messages[error.code] || error.message || "操作失败，请稍后重试。";
  }

  async function copyRoomCode() {
    if (!state.room) {
      return;
    }
    try {
      await copyText(state.room.id);
      showToast("房间码已复制。", "success");
    } catch (error) {
      showToast(error.message, "error");
    }
  }

  async function copyInviteLink() {
    if (!state.room) {
      return;
    }
    const url = new URL(window.location.href);
    url.searchParams.set("room", state.room.id);
    try {
      await copyText(url.toString());
      showToast("邀请链接已复制，发给队友吧。", "success");
    } catch (error) {
      showToast(error.message, "error");
    }
  }

  async function copyText(text) {
    if (navigator.clipboard?.writeText) {
      try {
        await navigator.clipboard.writeText(text);
        return;
      } catch {
        // Clipboard API can be denied; fall through to the textarea fallback.
      }
    }

    const textarea = document.createElement("textarea");
    textarea.value = text;
    textarea.setAttribute("readonly", "");
    textarea.style.position = "fixed";
    textarea.style.opacity = "0";
    document.body.appendChild(textarea);
    textarea.select();
    const copied = document.execCommand("copy");
    textarea.remove();

    if (!copied) {
      throw new Error("复制失败，请手动选择房间码。");
    }
  }

  function showToast(message, type = "info") {
    window.clearTimeout(state.toastTimer);
    el.toast.textContent = message;
    el.toast.dataset.type = type;
    el.toast.classList.add("is-visible");
    state.toastTimer = window.setTimeout(() => {
      el.toast.classList.remove("is-visible");
    }, 3400);
  }

  function setPlayerName(name) {
    const value = String(name || "").trim();
    state.playerName = value;
    el.createName.value = value;
    el.joinName.value = value;
    if (value) {
      storageSet(STORAGE_KEYS.playerName, value);
    }
  }

  function paintAvatar(node, name, id) {
    const hue = hashHue(id);
    node.textContent = initialOf(name);
    node.style.background = `linear-gradient(135deg, hsl(${hue} 62% 48%), hsl(${(hue + 38) % 360} 68% 32%))`;
  }

  function initialOf(name) {
    const text = String(name || "").trim();
    if (!text) {
      return "?";
    }
    return Array.from(text)[0].toUpperCase();
  }

  function hashHue(value) {
    let hash = 0;
    for (const char of String(value || "")) {
      hash = (hash * 31 + char.codePointAt(0)) | 0;
    }
    return Math.abs(hash) % 360;
  }

  function joinedLabel(value) {
    const joinedAt = new Date(value).getTime();
    if (!Number.isFinite(joinedAt)) {
      return "已加入";
    }

    const seconds = Math.max(0, (Date.now() - joinedAt) / 1000);
    if (seconds < 60) {
      return "刚刚加入";
    }
    const minutes = Math.floor(seconds / 60);
    if (minutes < 60) {
      return `${minutes} 分钟前加入`;
    }
    return `${Math.floor(minutes / 60)} 小时前加入`;
  }

  function shortRoomCode(roomId) {
    if (!roomId || roomId.length <= 16) {
      return roomId || "room_...";
    }
    return `${roomId.slice(0, 9)}…${roomId.slice(-4)}`;
  }

  function roomHasPlayer(room, playerId) {
    return Array.isArray(room?.players) && room.players.some((player) => player.id === playerId);
  }

  function getRoomIdFromUrl() {
    return normalizeRoomId(new URLSearchParams(window.location.search).get("room") || "");
  }

  function normalizeRoomId(input) {
    let value = String(input || "").trim();
    if (!value) {
      return "";
    }

    try {
      const url = new URL(value, window.location.origin);
      const fromQuery = url.searchParams.get("room");
      if (fromQuery) {
        value = fromQuery.trim();
      }
    } catch {
      // A raw room code is expected to fail URL parsing only in unusual cases;
      // use it as-is.
    }

    return value.replace(/^#/, "").slice(0, 128);
  }

  function updateRoomURL(roomId) {
    const url = new URL(window.location.href);
    url.searchParams.set("room", roomId);
    window.history.replaceState({}, "", `${url.pathname}?${url.searchParams.toString()}`);
  }

  function getOrCreatePlayerId() {
    const stored = storageGet(STORAGE_KEYS.playerId);
    if (stored && PLAYER_ID_PATTERN.test(stored)) {
      return stored;
    }

    let random = "";
    if (window.crypto?.getRandomValues) {
      const values = window.crypto.getRandomValues(new Uint32Array(2));
      random = Array.from(values, (value) => value.toString(36)).join("");
    } else {
      random = Math.random().toString(36).slice(2, 12) + Date.now().toString(36);
    }

    const playerId = `player_${random}`.slice(0, 64);
    storageSet(STORAGE_KEYS.playerId, playerId);
    return playerId;
  }

  function storageGet(key) {
    try {
      return window.localStorage.getItem(key);
    } catch {
      return null;
    }
  }

  function storageSet(key, value) {
    try {
      window.localStorage.setItem(key, value);
    } catch {
      // Storage can be unavailable in private windows; the session still works.
    }
  }

  function storageRemove(key) {
    try {
      window.localStorage.removeItem(key);
    } catch {
      // Ignore unavailable storage.
    }
  }
})();
