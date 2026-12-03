// Collapse and expand for the replies of a comment, and the one thing a pop-up
// needs from script: a page address that names something inside a pop-up opens that
// pop-up. Without this script the reply buttons stay hidden (the markup says hidden),
// every thread stays open, and a landing leaves the pop-up closed until the button of
// the band that opens it is pressed. It only changes attributes and text of elements
// already on the page: it builds no markup from strings and makes no request, it
// never closes a pop-up (Escape, a click on the page outside it and the Close
// buttons do), and the fitness rules on internal/server/static/** hold it to that.
(function () {
  "use strict";

  function flip(event) {
    var button = event.currentTarget;
    var replies = document.getElementById(button.getAttribute("aria-controls"));
    if (!replies) {
      return;
    }
    var open = button.getAttribute("aria-expanded") === "true";
    replies.hidden = open;
    button.setAttribute("aria-expanded", open ? "false" : "true");
    button.textContent = open ? "Show replies" : "Hide replies";
  }

  var buttons = document.querySelectorAll("button.toggle");
  for (var i = 0; i < buttons.length; i++) {
    buttons[i].hidden = false;
    buttons[i].addEventListener("click", flip);
  }

  // reveal opens the pop-up that holds the target of the address (#comments,
  // #comment-12, #feedback, #feedback-sent) and scrolls the target into view inside
  // it. An address that names nothing, or something outside every pop-up, does
  // nothing at all.
  function reveal() {
    var raw = location.hash.slice(1);
    if (!raw) {
      return;
    }
    var id;
    try {
      id = decodeURIComponent(raw);
    } catch (e) {
      id = raw;
    }
    var target = document.getElementById(id);
    var pop = target && target.closest("[popover]");
    if (!pop) {
      return;
    }
    try {
      if (!pop.matches(":popover-open") && pop.showPopover) {
        pop.showPopover();
      }
    } catch (e) {
      // A browser without pop-ups leaves them to the markup and the band's buttons.
    }
    if (target !== pop) {
      target.scrollIntoView({ block: "start" });
    }
  }

  reveal();
  window.addEventListener("hashchange", reveal);
})();
