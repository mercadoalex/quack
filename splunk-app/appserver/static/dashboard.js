require([
    'jquery',
    'splunkjs/mvc/simplexml/ready!'
], function($) {

    // =============================================================================
    // 🦆 QUACK Sound & Animation - Dashboard Auto-Load
    // =============================================================================

    var QUACK_SOUND = 'https://www.myinstants.com/media/sounds/quack.mp3';
    var lastPod = null;
    var quackEnabled = true;

    window.quack = function(podName, confidence) {
        if (!quackEnabled) return;

        // Remove existing notification
        $('#quack-notification').remove();

        // Create notification
        var html = '<div id="quack-notification" style="position:fixed;top:20px;right:20px;z-index:99999;animation:quackSlideIn 0.5s ease-out;">' +
            '<div style="display:flex;align-items:center;gap:12px;background:linear-gradient(135deg,#1a1a2e 0%,#16213e 100%);border:2px solid #f7bc38;border-radius:12px;padding:16px 20px;box-shadow:0 8px 32px rgba(247,188,56,0.3);min-width:320px;color:#fff;font-family:-apple-system,BlinkMacSystemFont,sans-serif;">' +
            '<div style="font-size:40px;animation:quackBounce 1s ease-in-out 3;">🦆</div>' +
            '<div style="flex:1;font-size:14px;line-height:1.4;"><strong style="font-size:16px;color:#f7bc38;">QUACK!</strong> Priority changed<br>' +
            '<span style="color:#aaa;font-size:12px;">' + podName + ' → HIGH PRIORITY (' + Math.round(confidence * 100) + '%)</span></div>' +
            '<div onclick="$(\'#quack-notification\').remove()" style="cursor:pointer;color:#666;font-size:18px;padding:4px;">✕</div>' +
            '</div></div>';

        $('body').append(html);

        // Play sound
        try { new Audio(QUACK_SOUND).play(); } catch(e) {}

        // Auto-dismiss
        setTimeout(function() {
            $('#quack-notification').fadeOut(300, function() { $(this).remove(); });
        }, 5000);

        console.log('🦆 QUACK! ' + podName + ' prioritized (' + Math.round(confidence * 100) + '%)');
    };

    // Inject CSS
    $('head').append('<style>' +
        '@keyframes quackSlideIn { from { transform: translateX(100%); opacity: 0; } to { transform: translateX(0); opacity: 1; } }' +
        '@keyframes quackBounce { 0%,100% { transform: translateY(0); } 25% { transform: translateY(-10px) rotate(-5deg); } 75% { transform: translateY(-5px) rotate(5deg); } }' +
        '.quack-toggle { position:fixed;bottom:20px;right:20px;z-index:99998;background:#1a1a2e;border:2px solid #f7bc38;border-radius:50%;width:50px;height:50px;display:flex;align-items:center;justify-content:center;font-size:24px;cursor:pointer;box-shadow:0 4px 12px rgba(0,0,0,0.3);transition:transform 0.2s; }' +
        '.quack-toggle:hover { transform: scale(1.1); }' +
        '</style>');

    // Add toggle button
    $('body').append('<div class="quack-toggle" title="Toggle QUACK notifications (click to test)">🦆</div>');
    $('.quack-toggle').on('click', function() {
        window.quack('redis-target', 0.94);
    });

    // Poll for changes in the dashboard
    setInterval(function() {
        var panels = $('.single-result .single-value');
        if (panels.length >= 3) {
            var currentPod = $(panels[2]).text().trim();
            if (currentPod && currentPod !== lastPod && currentPod !== 'N/A' && currentPod !== '-' && currentPod.indexOf('No results') === -1) {
                lastPod = currentPod;
                window.quack(currentPod, 0.94);
            }
        }
    }, 10000);

    console.log('🦆 QUACK notifications loaded! Click the duck button or run: quack("redis-target", 0.95)');
});
