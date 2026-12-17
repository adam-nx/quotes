// quotes — tiny glue for the quote form and the "who's adding?" picker.
// htmx handles the list navigation; this only does what htmx shouldn't.
(function () {
	'use strict';

	// "who's adding?" — persist the pick in a cookie, then reload so the
	// server stamps it on every subsequent change.
	var userSelect = document.getElementById('user-select');
	if (userSelect) {
		userSelect.addEventListener('change', function () {
			document.cookie =
				'user=' + encodeURIComponent(userSelect.value) +
				'; path=/; max-age=31536000; samesite=lax';
			location.reload();
		});
	}

	// nav menu: clicking anywhere outside an open <details class="menu">
	// closes it. delegated on the document; navigation itself is a full
	// load so the menu self-closes anyway — this is polish for taps on
	// the page background.
	document.addEventListener('click', function (e) {
		var open = document.querySelector('details.menu[open]');
		if (!open) return;
		if (e.target.closest('details.menu')) return;
		open.removeAttribute('open');
	});

	// tap a quote card → edit it. delegated on the document so htmx-swapped
	// list fragments get it too. cards carry data-id (list, kid pages,
	// landing — the quote page is not a tap target, it has edit/delete).
	// clicks on links/buttons are theirs (the date link goes to the quote
	// view), and an active text selection means the reader is selecting, not
	// tapping.
	document.addEventListener('click', function (e) {
		var card = e.target.closest('.quote[data-id]');
		if (!card) return;
		if (e.target.closest('a, button')) return;
		var sel = window.getSelection();
		if (sel && !sel.isCollapsed) return;
		location.href = '/quotes/' + card.getAttribute('data-id') + '/edit';
	});

	// copy button: data-copy carries the shareable plain text rendered
	// server-side (same format as the quote page), so hebrew and nikud
	// survive verbatim and this only has to move it to the clipboard.
	document.addEventListener('click', function (e) {
		var btn = e.target.closest('button.copy[data-copy]');
		if (!btn) return;
		copyText(btn.getAttribute('data-copy') || '');
	});

	function copyText(text) {
		if (navigator.clipboard && navigator.clipboard.writeText) {
			// async clipboard api — unavailable on the plain-http lan origin
			// (insecure context); fall back to the hidden-textarea trick.
			navigator.clipboard.writeText(text).then(
				function () { toast('copied ✓'); },
				function () { if (legacyCopy(text)) toast('copied ✓'); }
			);
			return;
		}
		if (legacyCopy(text)) toast('copied ✓');
	}

	function legacyCopy(text) {
		var ta = document.createElement('textarea');
		ta.value = text;
		ta.setAttribute('readonly', '');
		ta.style.position = 'fixed';
		ta.style.opacity = '0';
		document.body.appendChild(ta);
		ta.select();
		var ok = false;
		try { ok = document.execCommand('copy'); } catch (err) { /* ignore */ }
		ta.remove();
		return ok;
	}

	// one "copied ✓" toast (#toast in the layout, aria-live). re-clicks
	// refresh the timer; auto-hides after a couple of seconds.
	var toastTimer;
	function toast(msg) {
		var el = document.getElementById('toast');
		if (!el) return;
		el.textContent = msg;
		el.hidden = false;
		clearTimeout(toastTimer);
		toastTimer = setTimeout(function () { el.hidden = true; }, 2000);
	}

	// quote form: dynamic line rows. rows are renumbered client-side so the
	// numbered fields stay contiguous (speaker_0, text_0, speaker_1, …).
	var lines = document.getElementById('lines');
	if (!lines) return;

	function renumber() {
		Array.prototype.forEach.call(lines.children, function (row, i) {
			row.querySelector('.speaker-select').name = 'speaker_' + i;
			row.querySelector('.speaker-new').name = 'speaker_new_' + i;
			row.querySelector('.line-text').name = 'text_' + i;
		});
	}

	lines.addEventListener('change', function (e) {
		var select = e.target.closest('.speaker-select');
		if (!select) return;
		var nameInput = select.closest('.line-row').querySelector('.speaker-new');
		if (select.value === '__new__') {
			nameInput.hidden = false;
			nameInput.focus();
		} else {
			nameInput.hidden = true;
			nameInput.value = '';
		}
	});

	lines.addEventListener('click', function (e) {
		if (!e.target.closest('.remove')) return;
		e.target.closest('.line-row').remove();
		renumber();
	});

	document.getElementById('add-line').addEventListener('click', function () {
		var last = lines.querySelector('.line-row:last-child');
		if (!last) return;
		var row = last.cloneNode(true);
		row.querySelectorAll('input').forEach(function (el) {
			el.value = '';
		});
		var select = row.querySelector('.speaker-select');
		select.selectedIndex = 0;
		row.querySelector('.speaker-new').hidden = true;
		lines.appendChild(row);
		renumber();
		select.focus();
	});
})();