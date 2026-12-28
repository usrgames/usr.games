// usr.games' script for /account: signing in to the arcade with a code it mails, signing out, and
// deleting the account. The session is a cookie the relay sets, which no script can read. This page
// keeps one thing in the browser's storage, the handle, as a hint to the pages of games that post
// their runs that someone is signed in. Without the hint, nothing is asked of the relay until a
// visitor sends the form.
"use strict";

(() => {
  const form = document.getElementById("ask");
  if (!form) return;
  const relay = "https://relay.usr.games";
  const handleShape = /^[a-z0-9]{3,16}$/;
  // A ticket to pick a handle with, held to the shape tty1 holds it to: 43 letters of base64url.
  const ticketShape = /^[A-Za-z0-9_-]{43}$/;
  const said = document.getElementById("said");
  const signed = document.getElementById("signed");
  const label = form.querySelector("label");
  const field = document.getElementById("field");
  const send = form.querySelector("button");
  // The word of the link a visitor came by, which a game's page passes on in this page's address. It
  // is counted with a new account, and kept nowhere.
  const src = /^\?[a-z]{1,16}$/.test(location.search) ? location.search.slice(1) : undefined;

  // The hint, held to a handle's shape, as anything in the browser's storage may have been put
  // there by someone else. A browser that keeps nothing shows no one signed in on the games' pages.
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
      } catch { /* kept nowhere */ }
    },
    forget() {
      try {
        localStorage.removeItem("handle");
      } catch { /* nothing was kept */ }
    },
  };

  const tell = (...lines) => { said.textContent = lines.join(" "); };
  const handleOf = (data) => (typeof data.handle === "string" && handleShape.test(data.handle) ? data.handle : "");

  // One call to the relay's sign-in, /v2/PATH, with the session's cookie and JSON if there is
  // something to send: 30 seconds at most, and no redirect followed, since one would carry an email
  // or a code wherever it pointed. It answers the status, 0 for no answer the page may read, and the
  // JSON, if any.
  const call = async (method, path, body) => {
    try {
      // Inside the try: a browser without AbortSignal.timeout gets no answer, said as such.
      const init = { method, credentials: "include", redirect: "error", signal: AbortSignal.timeout(30000) };
      if (body) {
        init.headers = { "Content-Type": "application/json" };
        init.body = JSON.stringify(body);
      }
      const answer = await fetch(relay + "/v2/" + path, init);
      let data = null;
      try {
        data = await answer.json();
      } catch { /* no body, or none the arcade wrote */ }
      return { status: answer.status, data: data !== null && typeof data === "object" ? data : {} };
    } catch {
      return { status: 0, data: {} };
    }
  };

  // A refusal in the arcade's own words, as tty1 prints them: a sentence, with no character that
  // is not text. No answer, an answer refused for its redirect, or a reply that is none of the
  // arcade's refusals is sign-in not answering.
  const silent = "The arcade's sign-in is not answering; try again later.";
  const refusal = (r) => typeof r.data.error === "string" && typeof r.data.kind === "string";
  const refused = (r) => {
    const words = refusal(r) ? r.data.error.replace(/[\p{Cc}\p{Cf}]/gu, "").trim().slice(0, 200) : "";
    tell(words ? words[0].toUpperCase() + words.slice(1) + (words.endsWith(".") ? "" : ".") : silent);
  };

  // What the form asks for, a step at a time: its label, the field's type and what a browser may
  // fill it with, its button, and the most it takes, so that what is sent stays within what the
  // arcade reads (the longest email, a code's six digits, a handle's 16). A code typed while
  // deleting deletes.
  const steps = {
    email: ["Email", "email", "email", "Send a code", 254],
    code: ["Code", "text", "one-time-code", "Sign in", 6],
    handle: ["Handle", "text", "username", "Create account", 16],
    confirm: ["", "text", "off", "Delete account", 0],
  };
  let step = "email", email = "", ticket = "", deleting = "";

  // Asking for an email starts over, so a delete armed before it is dropped: a sign-out, or a
  // session found ended, in flight while Delete was pressed, must not leave the next sign-in
  // deleting. The handle typed to confirm a delete is the one way on to the email that keeps it.
  const ask = (name, focus = true) => {
    const [words, type, fill, button, most] = steps[name];
    if (name === "email") deleting = "";
    step = name;
    label.textContent = name === "confirm" ? `Type ${deleting} to go on:` : words;
    field.type = type;
    field.autocomplete = fill;
    if (name === "code") field.inputMode = "numeric";
    else field.removeAttribute("inputmode");
    field.value = "";
    if (most) field.maxLength = most;
    else field.removeAttribute("maxlength");
    send.textContent = name === "code" && deleting ? "Delete account" : button;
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
  // blocks the cookie would otherwise show someone signed in whom the arcade does not know.
  const kept = async (handle) => {
    const r = await call("GET", "whoami");
    if (r.status === 401) {
      hint.forget();
      ask("email");
      return tell("Your browser did not keep the sign-in. If it blocks cookies, allow them for usr.games and try again.");
    }
    // The code signed in; with no answer from whoami, the next visit asks again.
    hint.set(handleOf(r.data) || handle);
    signedIn(handleOf(r.data) || handle);
    if (!handleOf(r.data) && !refusal(r)) tell(silent);
  };

  // The delete, once a new code signed in again. The account goes only if the code was for the
  // handle typed; a code for another email signed that account in instead, and an email with no
  // account changed nothing.
  const remove = async (handle) => {
    const was = deleting;
    deleting = "";
    if (handle !== was) return handle ? kept(handle) : signedIn(was);
    const r = await call("DELETE", "account");
    if (r.status === 204 || r.status === 401) {
      hint.forget();
      ask("email");
      return r.status === 204 ? tell(`The account ${was} is deleted.`) : refused(r);
    }
    signedIn(was);
    refused(r);
  };

  const sends = {
    async email(value) {
      const r = await call("POST", "login", { email: value });
      if (r.status !== 202) return refused(r);
      email = value;
      ask("code");
      tell(`A code is on its way to ${value}. It is good for 10 minutes.`);
    },

    async code(value) {
      const r = await call("POST", "login/code", { email, code: value });
      const handle = r.status === 200 ? handleOf(r.data) : "";
      const given = r.status === 200 && typeof r.data.ticket === "string" && ticketShape.test(r.data.ticket) ? r.data.ticket : "";
      if (!handle && !given) {
        refused(r);
        if (r.data.kind === "no-code") ask("email", false);
        return;
      }
      if (deleting) return remove(handle);
      if (handle) return kept(handle);
      ticket = given;
      ask("handle");
      tell("Pick a handle, the name other players see, and everyone sees on the day's boards: 3 to 16 lowercase letters and digits.");
    },

    async handle(value) {
      const r = await call("POST", "account", { ticket, handle: value, src });
      const handle = r.status === 201 ? handleOf(r.data) : "";
      if (handle) return kept(handle);
      refused(r);
      if (r.data.kind === "no-ticket") ask("email", false);
    },

    async confirm(value) {
      if (value !== deleting) return signedIn(deleting);
      const typed = deleting;
      ask("email");
      deleting = typed;
    },
  };

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    if (send.disabled) return;
    send.disabled = true;
    try {
      // A script may set more than the field takes; it is cut to the step's most all the same.
      await sends[step](field.value.trim().slice(0, steps[step][4] || undefined));
    } finally {
      send.disabled = false;
    }
  });

  document.getElementById("out").addEventListener("click", async (e) => {
    const button = e.currentTarget;
    button.disabled = true;
    const r = await call("POST", "logout");
    button.disabled = false;
    if (r.status !== 204 && r.status !== 401) return refused(r);
    hint.forget();
    ask("email");
    tell("Signed out.");
  });

  document.getElementById("delete").addEventListener("click", () => {
    deleting = hint.get();
    if (!deleting) return ask("email");
    ask("confirm");
    tell(`This deletes the account ${deleting} at once, with its scores, tickets and prizes.`, "To make sure it is you, we mail you a new code first.");
  });

  // Someone signed in here before: say so at once, then ask the arcade whether the session is
  // still good. Nobody signed in: ask the arcade nothing.
  const was = hint.get();
  if (!was) return ask("email", false);
  signedIn(was);
  call("GET", "whoami").then((r) => {
    const handle = handleOf(r.data);
    if (r.status === 401) {
      hint.forget();
      tell("");
      ask("email", false);
    } else if (handle && handle !== was) {
      hint.set(handle);
      signedIn(handle);
    } else if (!handle && !refusal(r)) {
      tell(silent);
    }
  });
})();
