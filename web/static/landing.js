/* Главная до входа: немного жизни поверх CSS. Всё необязательное: без скрипта
   страница целиком работает и выглядит так же, только без реакции на курсор.
   - сцена с колодой наклоняется за курсором (3D);
   - карточки подсвечиваются там, где курсор;
   - цифры из базы досчитывают до своего значения, когда попадают на экран. */
(function () {
    'use strict';
    var calm = window.matchMedia && matchMedia('(prefers-reduced-motion: reduce)').matches;
    var fine = window.matchMedia && matchMedia('(pointer: fine)').matches;
    if (calm) return;

    // 3D-наклон сцены.
    var stage = document.querySelector('.lp-stage'), tilt = stage && stage.querySelector('.lp-tilt');
    if (stage && tilt && fine) {
        stage.addEventListener('pointermove', function (e) {
            var r = stage.getBoundingClientRect();
            var x = (e.clientX - r.left) / r.width - .5, y = (e.clientY - r.top) / r.height - .5;
            tilt.style.setProperty('--tx', (x * 18).toFixed(2) + 'deg');
            tilt.style.setProperty('--ty', (-y * 14).toFixed(2) + 'deg');
        });
        stage.addEventListener('pointerleave', function () {
            tilt.style.setProperty('--tx', '0deg');
            tilt.style.setProperty('--ty', '0deg');
        });
    }

    // Подсветка за курсором.
    if (fine) {
        document.querySelectorAll('.lp-tile, .lp-way').forEach(function (el) {
            el.addEventListener('pointermove', function (e) {
                var r = el.getBoundingClientRect();
                el.style.setProperty('--mx', (e.clientX - r.left) + 'px');
                el.style.setProperty('--my', (e.clientY - r.top) + 'px');
            });
        });
    }

    // Досчёт цифр.
    var nums = document.querySelectorAll('.lp-stats [data-n]');
    if (!nums.length || !('IntersectionObserver' in window)) return;
    var fmt = function (n) { return String(n).replace(/\B(?=(\d{3})+(?!\d))/g, '\u00a0'); };
    var io = new IntersectionObserver(function (list) {
        list.forEach(function (it) {
            if (!it.isIntersecting) return;
            io.unobserve(it.target);
            var el = it.target, to = parseInt(el.getAttribute('data-n'), 10) || 0, t0 = null, dur = 1400;
            var step = function (t) {
                if (t0 === null) t0 = t;
                var p = Math.min(1, (t - t0) / dur), k = 1 - Math.pow(1 - p, 3);
                el.textContent = fmt(Math.round(to * k));
                if (p < 1) requestAnimationFrame(step);
            };
            requestAnimationFrame(step);
        });
    }, { threshold: .6 });
    nums.forEach(function (el) {
        if (el.getBoundingClientRect().top > innerHeight) { el.textContent = '0'; io.observe(el); }
    });
})();
