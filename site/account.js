// usr.games' script for /account: signing in to the arcade with a code it mails, signing out, and
// deleting the account. The session is a cookie the relay sets, which no script can read. This page
// keeps one thing in the browser's storage, the handle, as a hint for the pages of games with a
// board that someone is signed in. Without the hint, nothing is asked of the relay until a visitor
// sends the form.
"use strict";

(() => {
  const form = document.getElementById("ask");
  if (!form) return;
  const relay = "https://relay.usr.games";
  const handleShape = /^[a-z0-9]{3,16}$/;
  const ticketShape = /^[A-Za-z0-9_-]{43}$/;
  const said = document.getElementById("said");
  const signed = document.getElementById("signed");
  const label = form.querySelector("label");
  const field = document.getElementById("field");
  const send = form.querySelector("button");

  // The hint: the handle of whoever signed in here, held to a handle's shape, as anything in the
  // browser's storage may have been put there by someone else.
  const hint = {
    get() {
      try {
        const h = localStorage.getItem("handle");
        return h && handleShape.test(h) ? h : "";
      } catch {
        return "";
      }
    },
    set(h) {
      try {
        localStorage.setItem("handle", h);
      } catch { /* a browser that keeps nothing shows no one signed in on the games' pages */ }
    },
    forget() {
      try {
        localStorage.removeItem("handle");
      } catch { /* nothing was kept */ }
    },
  };

  const tell = (...lines) => { said.textContent = lines.join(" "); };

  // The arcade's words of a refusal, as a sentence, as tty1 prints them. An answer that is not one of
  // the arcade's refusals, or no answer, is the arcade not answering, in tty1's words.
  const notAnswering = "The arcade's sign-in is not answering; try again later.";
  const refused = (r) => {
    const { error, kind } = r.data;
    const words = typeof error === "string" && typeof kind === "string" ? error.replace(/[\p{Cc}\p{Cf}]/gu, "").trim().slice(0, 200) : "";
    if (!words) return notAnswering;
    return words[0].toUpperCase() + words.slice(1) + (words.endsWith(".") ? "" : ".");
  };

  // One call to the relay's sign-in, /v2/PATH, with the session's cookie, and JSON if there is
  // something to send, as tty1 makes it: 30 seconds at most, and no redirect followed, since one
  // would carry an email or a code to wherever it pointed. It answers the status, 0 for none, and
  // the JSON, if any.
  const call = async (method, path, body) => {
    const init = { method, credentials: "include", redirect: "error", signal: AbortSignal.timeout(30000) };
    if (body) {
      init.headers = { "Content-Type": "application/json" };
      init.body = JSON.stringify(body);
    }
    try {
      const answer = await fetch(relay + "/v2/" + path, init);
      let data = {};
      try {
        data = (await answer.json()) ?? {};
      } catch { /* no body, or none the arcade wrote */ }
      return { status: answer.status, data: typeof data === "object" ? data : {} };
    } catch {
      return { status: 0, data: {} };
    }
  };

  // What the form asks for: its label, its field and its button, a step at a time.
  const steps = {
    email: { label: "Email", type: "email", auto: "email", send: "Send a code" },
    code: { label: "Code", type: "text", auto: "one-time-code", mode: "numeric", send: "Sign in" },
    handle: { label: "Handle", type: "text", auto: "username", send: "Create account" },
    confirm: { label: "", type: "text", auto: "off", send: "Delete account" },
  };
  let step = "email", email = "", ticket = "", deleting = "";

  const ask = (name, focus = true) => {
    const s = steps[name];
    step = name;
    label.textContent = name === "confirm" ? `Type ${deleting} to go on:` : s.label;
    field.type = s.type;
    field.autocomplete = s.auto;
    if (s.mode) field.inputMode = s.mode;
    else field.removeAttribute("inputmode");
    field.value = "";
    send.textContent = name === "code" && deleting ? "Delete account" : s.send;
    signed.hidden = true;
    form.hidden = false;
    if (focus) field.focus();
  };

  const signedIn = (handle) => {
    deleting = "";
    form.hidden = true;
    signed.hidden = false;
    tell(`Signed in as ${handle}.`);
  };

  // A sign-in is kept only once the arcade, asked with the cookie, knows who it is: a browser that
  // blocks the cookie would otherwise show someone signed in whom the arcade does not know. It
  // answers whether it was kept.
  const kept = async (handle) => {
    const r = await call("GET", "whoami");
    if (r.status === 401) {
      hint.forget();
      tell("Your browser did not keep the sign-in. If it blocks cookies, allow them for usr.games and try again.");
      ask("email");
      return false;
    }
    if (r.status === 200 && typeof r.data.handle === "string" && handleShape.test(r.data.handle)) handle = r.data.handle;
    hint.set(handle);
    signedIn(handle);
    return true;
  };

  const sends = {
    async email(value) {
      const r = await call("POST", "login", { email: value });
      if (r.status !== 202) return tell(refused(r));
      email = value;
      tell(`A code is on its way to ${value}. It is good for 10 minutes.`);
      ask("code");
    },

    async code(value) {
      const r = await call("POST", "login/code", { email, code: value });
      const handle = typeof r.data.handle === "string" && handleShape.test(r.data.handle) ? r.data.handle : "";
      const newTicket = typeof r.data.ticket === "string" && ticketShape.test(r.data.ticket) ? r.data.ticket : "";
      if (r.status !== 200 || (!handle && !newTicket)) {
        if (r.status === 200) return tell(notAnswering);
        tell(refused(r));
        if (r.data.kind === "no-code") ask("email");
        return;
      }
      if (deleting) return remove(handle);
      if (handle) return kept(handle);
      ticket = newTicket;
      tell("Pick a handle, the name other players see: 3 to 16 lowercase letters and digits.");
      ask("handle");
    },

    async handle(value) {
      const r = await call("POST", "account", { ticket, handle: value });
      if (r.status === 201 && typeof r.data.handle === "string" && handleShape.test(r.data.handle)) return kept(r.data.handle);
      tell(r.status === 201 ? notAnswering : refused(r));
      if (r.data.kind === "no-ticket") ask("email");
    },

    async confirm(value) {
      if (value !== deleting) {
        tell("Nothing was deleted.");
        form.hidden = true;
        signed.hidden = false;
        deleting = "";
        return;
      }
      ask("email");
    },
  };

  // The delete, once a new code signed in again the account the player typed the handle of. A code
  // for another email signs in that account, or none, and deletes nothing.
  const remove = async (handle) => {
    const was = deleting;
    if (handle !== was) {
      if (!handle) {
        signedIn(was);
        return tell("Nothing was deleted.");
      }
      if (await kept(handle)) tell(`Signed in as ${hint.get() || handle}.`, "Nothing was deleted.");
      return;
    }
    const r = await call("DELETE", "account");
    if (r.status === 204) {
      deleting = "";
      hint.forget();
      tell(`The account ${was} is deleted.`);
      return ask("email");
    }
    if (r.status === 401) {
      deleting = "";
      hint.forget();
      tell(refused(r));
      return ask("email");
    }
    signedIn(was);
    tell(refused(r));
  };

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    if (send.disabled) return;
    send.disabled = true;
    try {
      await sends[step](field.value.trim());
    } finally {
      send.disabled = false;
    }
  });

  document.getElementById("out").addEventListener("click", async (e) => {
    const button = e.currentTarget;
    button.disabled = true;
    const r = await call("POST", "logout");
    button.disabled = false;
    if (r.status !== 204 && r.status !== 401) return tell(refused(r));
    hint.forget();
    tell("Signed out.");
    ask("email");
  });

  document.getElementById("delete").addEventListener("click", () => {
    deleting = hint.get();
    if (!deleting) return ask("email");
    tell(`This deletes the account ${deleting} at once, with its scores, tickets and prizes.`, "To make sure it is you, we mail you a new code first.");
    ask("confirm");
  });

  // Someone signed in here before: say so at once, then ask the arcade whether the session is
  // still good. Nobody signed in: ask the arcade nothing.
  const was = hint.get();
  if (!was) return ask("email", false);
  signedIn(was);
  call("GET", "whoami").then((r) => {
    if (r.status === 401) {
      hint.forget();
      tell("");
      ask("email", false);
    } else if (r.status === 200 && typeof r.data.handle === "string" && handleShape.test(r.data.handle) && r.data.handle !== was) {
      hint.set(r.data.handle);
      signedIn(r.data.handle);
    }
  });
})();
