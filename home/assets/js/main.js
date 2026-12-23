/* Meerkat 介绍站 · 交互脚本（无依赖） */
(function () {
  "use strict";

  /* 顶部导航：滚动后加阴影 */
  var header = document.querySelector(".site-header");
  if (header) {
    var onScroll = function () {
      header.classList.toggle("is-scrolled", window.scrollY > 8);
    };
    onScroll();
    window.addEventListener("scroll", onScroll, { passive: true });
  }

  /* 移动端导航 */
  var navToggle = document.querySelector(".nav-toggle");
  var nav = document.getElementById("mainNav");
  if (navToggle && nav) {
    var closeNav = function () {
      nav.classList.remove("is-open");
      navToggle.classList.remove("is-active");
      navToggle.setAttribute("aria-expanded", "false");
    };

    navToggle.addEventListener("click", function () {
      var open = nav.classList.toggle("is-open");
      navToggle.classList.toggle("is-active", open);
      navToggle.setAttribute("aria-expanded", String(open));
    });

    nav.querySelectorAll("a").forEach(function (link) {
      link.addEventListener("click", closeNav);
    });

    document.addEventListener("keydown", function (event) {
      if (event.key === "Escape" && nav.classList.contains("is-open")) {
        closeNav();
        navToggle.focus();
      }
    });

    document.addEventListener("click", function (event) {
      if (
        nav.classList.contains("is-open") &&
        !nav.contains(event.target) &&
        !navToggle.contains(event.target)
      ) {
        closeNav();
      }
    });
  }

  /* 滚动出现动画 */
  var revealItems = document.querySelectorAll(".reveal");
  if (revealItems.length) {
    if (!("IntersectionObserver" in window)) {
      revealItems.forEach(function (el) {
        el.classList.add("is-visible");
      });
    } else {
      var io = new IntersectionObserver(
        function (entries) {
          entries.forEach(function (entry) {
            if (entry.isIntersecting) {
              entry.target.classList.add("is-visible");
              io.unobserve(entry.target);
            }
          });
        },
        { threshold: 0.1, rootMargin: "0px 0px -36px 0px" }
      );
      revealItems.forEach(function (el, index) {
        el.style.transitionDelay = (index % 4) * 65 + "ms";
        io.observe(el);
      });
    }
  }

  /* 截图切换 Tabs */
  document.querySelectorAll("[data-tabs]").forEach(function (root) {
    var buttons = Array.prototype.slice.call(root.querySelectorAll('[role="tab"]'));
    var panels = Array.prototype.slice.call(root.querySelectorAll('[role="tabpanel"]'));
    if (!buttons.length || !panels.length) return;

    var activate = function (id) {
      buttons.forEach(function (btn) {
        var on = btn.dataset.tab === id;
        btn.setAttribute("aria-selected", String(on));
        btn.tabIndex = on ? 0 : -1;
      });
      panels.forEach(function (panel) {
        panel.classList.toggle("is-active", panel.dataset.panel === id);
      });
    };

    buttons.forEach(function (btn, index) {
      btn.addEventListener("click", function () {
        activate(btn.dataset.tab);
      });
      btn.addEventListener("keydown", function (event) {
        if (event.key !== "ArrowRight" && event.key !== "ArrowLeft") return;
        event.preventDefault();
        var step = event.key === "ArrowRight" ? 1 : -1;
        var next = (index + step + buttons.length) % buttons.length;
        buttons[next].focus();
        activate(buttons[next].dataset.tab);
      });
    });
  });

  /* 代码复制 */
  document.querySelectorAll("[data-copy]").forEach(function (btn) {
    btn.addEventListener("click", function () {
      var block = btn.closest(".code-block");
      var code = block ? block.querySelector("code") : null;
      if (!code) return;
      var text = code.innerText;

      var done = function () {
        var original = btn.dataset.label || btn.textContent;
        btn.dataset.label = original;
        btn.textContent = "已复制 ✓";
        btn.classList.add("is-copied");
        window.clearTimeout(btn._copyTimer);
        btn._copyTimer = window.setTimeout(function () {
          btn.textContent = original;
          btn.classList.remove("is-copied");
        }, 1600);
      };

      var fallback = function () {
        var area = document.createElement("textarea");
        area.value = text;
        area.setAttribute("readonly", "");
        area.style.position = "fixed";
        area.style.top = "-1000px";
        area.style.opacity = "0";
        document.body.appendChild(area);
        area.select();
        try {
          document.execCommand("copy");
        } catch (err) {
          /* 忽略：不支持复制的环境 */
        }
        area.remove();
        done();
      };

      if (navigator.clipboard && window.isSecureContext) {
        navigator.clipboard.writeText(text).then(done).catch(fallback);
      } else {
        fallback();
      }
    });
  });

  /* 文档页：速查卡搜索（按 / 聚焦，Esc 清空） */
  var docSearch = document.getElementById("docSearch");
  if (docSearch) {
    var cards = Array.prototype.slice.call(document.querySelectorAll(".quick-card"));
    var empty = document.querySelector(".quick-empty");

    var filterCards = function () {
      var query = docSearch.value.trim().toLowerCase();
      var visible = 0;
      cards.forEach(function (card) {
        var hit = !query || card.textContent.toLowerCase().indexOf(query) !== -1;
        card.hidden = !hit;
        if (hit) visible += 1;
      });
      if (empty) empty.style.display = visible ? "none" : "block";
    };

    docSearch.addEventListener("input", filterCards);

    document.addEventListener("keydown", function (event) {
      var tag = (document.activeElement && document.activeElement.tagName) || "";
      if (event.key === "/" && tag !== "INPUT" && tag !== "TEXTAREA") {
        event.preventDefault();
        docSearch.focus();
        docSearch.select();
      }
      if (event.key === "Escape" && document.activeElement === docSearch) {
        docSearch.value = "";
        filterCards();
        docSearch.blur();
      }
    });

    filterCards();
  }

  /* 文档页：侧边目录滚动高亮 */
  var docLinks = Array.prototype.slice.call(document.querySelectorAll(".docs-nav a[href^='#']"));
  if (docLinks.length) {
    var sections = docLinks
      .map(function (link) {
        return document.querySelector(link.getAttribute("href"));
      })
      .filter(Boolean);

    var spy = function () {
      var marker = window.scrollY + 140;
      var current = sections[0];
      sections.forEach(function (section) {
        var top = section.getBoundingClientRect().top + window.scrollY;
        if (top <= marker) current = section;
      });
      if (!current) return;
      var atBottom = window.innerHeight + window.scrollY >= document.documentElement.scrollHeight - 4;
      if (atBottom) current = sections[sections.length - 1];
      docLinks.forEach(function (link) {
        link.classList.toggle("is-active", link.getAttribute("href") === "#" + current.id);
      });
    };

    spy();
    window.addEventListener("scroll", spy, { passive: true });
    window.addEventListener("resize", spy);

    docLinks.forEach(function (link) {
      link.addEventListener("click", function (event) {
        var target = document.querySelector(link.getAttribute("href"));
        if (!target) return;
        event.preventDefault();
        target.scrollIntoView({ behavior: "smooth", block: "start" });
        if (history.replaceState) history.replaceState(null, "", link.getAttribute("href"));
      });
    });
  }

  /* 回到顶部按钮 */
  var backToTop = document.querySelector(".back-to-top");
  if (backToTop) {
    var toggleBackToTop = function () {
      backToTop.classList.toggle("is-visible", window.scrollY > 420);
    };
    toggleBackToTop();
    window.addEventListener("scroll", toggleBackToTop, { passive: true });
    backToTop.addEventListener("click", function () {
      var reduce = window.matchMedia && window.matchMedia("(prefers-reduced-motion: reduce)").matches;
      window.scrollTo({ top: 0, behavior: reduce ? "auto" : "smooth" });
    });
  }

  /* 顶部滚动进度条与回到顶部按钮进度环 */
  var scrollProgress = document.querySelector(".scroll-progress");
  if (scrollProgress || backToTop) {
    var updateProgress = function () {
      var max = document.documentElement.scrollHeight - window.innerHeight;
      var ratio = max > 0 ? Math.min(1, Math.max(0, window.scrollY / max)) : 0;
      if (scrollProgress) scrollProgress.style.transform = "scaleX(" + ratio + ")";
      if (backToTop) backToTop.style.setProperty("--progress", String(Math.round(ratio * 100)));
    };
    updateProgress();
    window.addEventListener("scroll", updateProgress, { passive: true });
    window.addEventListener("resize", updateProgress);
  }

  /* 页脚年份 */
  document.querySelectorAll("[data-year]").forEach(function (el) {
    el.textContent = String(new Date().getFullYear());
  });
})();
