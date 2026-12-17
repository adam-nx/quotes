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