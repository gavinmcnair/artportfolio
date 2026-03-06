/* ========================================
   artportfolio — Public JS
   ======================================== */

(function () {
  'use strict';

  // --- State ---
  var currentCategory = null;
  var currentLightboxImages = [];
  var currentLightboxIndex = 0;
  var lazyObserver = null;

  // --- DOM refs ---
  var grid, filterBar, lightbox, lightboxImg, lightboxCounter, lightboxSpinner;

  // =============================================
  // Initialisation
  // =============================================
  document.addEventListener('DOMContentLoaded', function () {
    grid = document.getElementById('gallery-grid');
    filterBar = document.querySelector('.filter-bar');
    lightbox = document.getElementById('lightbox');
    lightboxImg = document.getElementById('lightbox-img');
    lightboxCounter = document.getElementById('lightbox-counter');
    lightboxSpinner = document.querySelector('.lightbox-spinner');

    initHeader();
    initLightbox();
    initMobileNav();
    loadCategories();
  });

  // =============================================
  // Header scroll effect
  // =============================================
  function initHeader() {
    var header = document.querySelector('.site-header');
    if (!header) return;
    window.addEventListener('scroll', function () {
      header.classList.toggle('scrolled', window.scrollY > 20);
    }, { passive: true });
  }

  // =============================================
  // Load categories from API and build filters
  // =============================================
  function loadCategories() {
    fetch('/api/categories')
      .then(function (r) { return r.json(); })
      .then(function (categories) {
        if (!categories || categories.length === 0) {
          grid.innerHTML = '<p class="gallery-empty">No categories yet. Add some in the admin panel.</p>';
          return;
        }

        // Build filter buttons
        filterBar.innerHTML = '';
        categories.forEach(function (cat, i) {
          var btn = document.createElement('button');
          btn.className = 'filter-btn' + (i === 0 ? ' active' : '');
          btn.dataset.category = cat.slug;
          btn.textContent = cat.name;
          btn.addEventListener('click', function () {
            if (cat.slug === currentCategory) return;
            filterBar.querySelectorAll('.filter-btn').forEach(function (b) {
              b.classList.remove('active');
            });
            btn.classList.add('active');
            loadImages(cat.slug);
          });
          filterBar.appendChild(btn);
        });

        // Load first category
        loadImages(categories[0].slug);
      })
      .catch(function () {
        grid.innerHTML = '<p class="gallery-empty">Failed to load categories.</p>';
      });
  }

  // =============================================
  // Load images from API
  // =============================================
  function loadImages(slug) {
    currentCategory = slug;

    // Fade out existing cards
    var existing = grid.querySelectorAll('.gallery-card');
    existing.forEach(function (card) {
      card.style.opacity = '0';
      card.style.transform = 'scale(0.96)';
    });

    setTimeout(function () {
      // Stale response guard: if category changed during the timeout, abort
      if (slug !== currentCategory) return;

      fetch('/api/images?category=' + encodeURIComponent(slug))
        .then(function (r) { return r.json(); })
        .then(function (images) {
          // Stale response guard: if category changed during the fetch, discard
          if (slug !== currentCategory) return;

          grid.innerHTML = '';

          if (!images || images.length === 0) {
            grid.innerHTML = '<p class="gallery-empty">No images in this category yet.</p>';
            return;
          }

          images.forEach(function (img) {
            var card = document.createElement('div');
            card.className = 'gallery-card';
            card.dataset.full = '/uploads/' + img.filename;
            card.setAttribute('tabindex', '0');
            card.setAttribute('role', 'button');

            var imgEl = document.createElement('img');
            imgEl.className = 'card-image lazy';
            imgEl.dataset.src = '/uploads/thumbs/' + img.filename;
            imgEl.alt = img.title;

            var caption = document.createElement('div');
            caption.className = 'card-caption';
            caption.textContent = img.title;

            card.appendChild(imgEl);
            card.appendChild(caption);
            grid.appendChild(card);
          });

          initLazyLoad();
        })
        .catch(function () {
          if (slug !== currentCategory) return;
          grid.innerHTML = '<p class="gallery-empty">Failed to load images.</p>';
        });
    }, 300);
  }

  // =============================================
  // Lightbox
  // =============================================
  function initLightbox() {
    if (!grid || !lightbox) return;

    var closeBtn = document.querySelector('.lightbox-close');
    var prevBtn = document.querySelector('.lightbox-prev');
    var nextBtn = document.querySelector('.lightbox-next');

    // Open lightbox on card click or keyboard activation
    grid.addEventListener('click', function (e) {
      var card = e.target.closest('.gallery-card');
      if (!card) return;
      openLightboxFromCard(card);
    });

    grid.addEventListener('keydown', function (e) {
      if (e.key !== 'Enter' && e.key !== ' ') return;
      var card = e.target.closest('.gallery-card');
      if (!card) return;
      e.preventDefault();
      openLightboxFromCard(card);
    });

    // Close button
    closeBtn.addEventListener('click', closeLightbox);

    // Click outside image
    lightbox.addEventListener('click', function (e) {
      if (e.target === lightbox || e.target === document.querySelector('.lightbox-content')) {
        closeLightbox();
      }
    });

    // Nav buttons
    prevBtn.addEventListener('click', function (e) {
      e.stopPropagation();
      navigateLightbox(-1);
    });
    nextBtn.addEventListener('click', function (e) {
      e.stopPropagation();
      navigateLightbox(1);
    });

    // Keyboard navigation + focus trap
    document.addEventListener('keydown', function (e) {
      if (!lightbox.classList.contains('active')) return;
      if (e.key === 'Escape') { closeLightbox(); return; }
      if (e.key === 'ArrowLeft') { navigateLightbox(-1); return; }
      if (e.key === 'ArrowRight') { navigateLightbox(1); return; }

      // Focus trap
      if (e.key === 'Tab') {
        var focusable = [closeBtn, prevBtn, nextBtn];
        var first = focusable[0];
        var last = focusable[focusable.length - 1];
        if (e.shiftKey) {
          if (document.activeElement === first) {
            e.preventDefault();
            last.focus();
          }
        } else {
          if (document.activeElement === last) {
            e.preventDefault();
            first.focus();
          }
        }
      }
    });

    // Touch swipe support
    var touchStartX = 0;
    lightbox.addEventListener('touchstart', function (e) {
      touchStartX = e.changedTouches[0].screenX;
    }, { passive: true });

    lightbox.addEventListener('touchend', function (e) {
      var diff = e.changedTouches[0].screenX - touchStartX;
      if (Math.abs(diff) > 50) {
        navigateLightbox(diff > 0 ? -1 : 1);
      }
    }, { passive: true });
  }

  function openLightboxFromCard(card) {
    currentLightboxImages = [];
    var allCards = grid.querySelectorAll('.gallery-card');
    var clickedIndex = 0;

    allCards.forEach(function (c, i) {
      var caption = c.querySelector('.card-caption');
      currentLightboxImages.push({
        src: c.dataset.full,
        title: caption ? caption.textContent : ''
      });
      if (c === card) clickedIndex = i;
    });

    currentLightboxIndex = clickedIndex;
    openLightbox();
  }

  function openLightbox() {
    lightbox.classList.add('active');
    document.body.style.overflow = 'hidden';
    showLightboxImage();
    var closeBtn = document.querySelector('.lightbox-close');
    if (closeBtn) closeBtn.focus();
  }

  function closeLightbox() {
    lightbox.classList.remove('active');
    document.body.style.overflow = '';
    lightboxImg.classList.remove('loaded');
    lightboxImg.src = '';
  }

  function navigateLightbox(dir) {
    currentLightboxIndex += dir;
    if (currentLightboxIndex < 0) currentLightboxIndex = currentLightboxImages.length - 1;
    if (currentLightboxIndex >= currentLightboxImages.length) currentLightboxIndex = 0;
    showLightboxImage();
  }

  function showLightboxImage() {
    lightboxImg.classList.remove('loaded');
    lightboxSpinner.style.display = 'block';

    var item = currentLightboxImages[currentLightboxIndex];
    lightboxImg.alt = item.title || 'Artwork';

    var img = new Image();
    img.onload = function () {
      lightboxImg.src = item.src;
      lightboxImg.classList.add('loaded');
      lightboxSpinner.style.display = 'none';
    };
    img.onerror = function () {
      lightboxSpinner.style.display = 'none';
      lightboxImg.classList.add('loaded');
      lightboxImg.alt = 'Failed to load image';
      lightboxImg.src = '';
    };
    img.src = item.src;

    var label = (currentLightboxIndex + 1) + ' of ' + currentLightboxImages.length;
    if (item.title) label = item.title + '  \u2014  ' + label;
    lightboxCounter.textContent = label;
  }

  // =============================================
  // Lazy Loading
  // =============================================
  function initLazyLoad() {
    var lazyImages = document.querySelectorAll('.card-image.lazy');
    if (!lazyImages.length) return;

    if (!('IntersectionObserver' in window)) {
      lazyImages.forEach(function (img) { lazyLoadImage(img); });
      return;
    }

    // Disconnect previous observer to prevent leak
    if (lazyObserver) {
      lazyObserver.disconnect();
    }

    lazyObserver = new IntersectionObserver(function (entries) {
      entries.forEach(function (entry) {
        if (entry.isIntersecting) {
          lazyLoadImage(entry.target);
          lazyObserver.unobserve(entry.target);
        }
      });
    }, { rootMargin: '200px' });

    lazyImages.forEach(function (img) { lazyObserver.observe(img); });
  }

  function lazyLoadImage(img) {
    var src = img.dataset.src;
    if (!src) return;
    img.src = src;
    img.onload = function () {
      img.classList.remove('lazy');
      img.classList.add('loaded');
    };
    img.onerror = function () {
      img.classList.remove('lazy');
      img.classList.add('loaded');
    };
  }

  // =============================================
  // Mobile Navigation
  // =============================================
  function initMobileNav() {
    var hamburger = document.querySelector('.hamburger');
    var navLinks = document.querySelector('.nav-links');
    if (!hamburger || !navLinks) return;

    hamburger.addEventListener('click', function () {
      var isOpen = hamburger.classList.toggle('active');
      navLinks.classList.toggle('open');
      hamburger.setAttribute('aria-expanded', isOpen ? 'true' : 'false');
    });

    navLinks.querySelectorAll('a').forEach(function (link) {
      link.addEventListener('click', function () {
        hamburger.classList.remove('active');
        navLinks.classList.remove('open');
        hamburger.setAttribute('aria-expanded', 'false');
      });
    });
  }

})();
