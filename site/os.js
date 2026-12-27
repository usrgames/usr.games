// Two lines install tty1, one for Windows and one for every other system, and a page holds both.
// This marks the page with the one its visitor needs, and style.css hides the other. It runs
// before anything is drawn, so no line shows and then goes. It keeps nothing and asks for
// nothing: the browser says which system it is on by itself. Without scripts both lines show.
"use strict";

document.documentElement.className = navigator.userAgent.includes("Windows NT") ? "on-windows" : "off-windows";
