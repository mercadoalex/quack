require(['jquery', 'splunkjs/mvc/simplexml/ready!'], function($) {
    // =============================================================================
    // 🦆 QUACK Sound & Animation
    // Plays a duck quack and shows a notification when the AI changes priority
    // =============================================================================

    var QUACK_CDN = 'https://www.myinstants.com/media/sounds/quack.mp3';
    var lastDecisionPod = null;
    var quackEnabled = true;

    function createQuackNotification(podName, confidence) {
        $('#quack-notification').remove();

        var html = '<div id="quack-notification" style="position:fixed;top:20px;right:20px;z-index:99999;animation:quackSlideIn 0.5s ease-out;">' +
            '<div style="display:flex;align-items:center;gap:12px;background:linear-gradient(135deg,#1a1a2e 0%,#16213e 100%);border:2px solid #f7bc38;border-radius:12px;padding:16px 20px;box-shadow:0 8px 32px rgba(247,188,56,0.3);min-width:320px;color:#fff;font-family:-apple-system,BlinkMacSystemFont,sans-serif;">' +
            '<div style="font-size:40px;animation:quackBounce 1s ease-in-out 3;">🦆</div>' +
            '<div style="flex:1;font-size:14px;line-height:1.4;"><strong style="font-size:16px;color:#f7bc38;">QUACK!</strong> Priority changed<br><span style="color:#aaa;font-size:12px;">' + podName + ' → HIGH PRIORITY (confidence: ' + Math.round(confidence * 100) + '%)</span></div>' +
            '<div onclick="document.getElementById(\'quack-notification\').remove()" style="cursor:pointer;color:#666;font-size:18px;padding:4px;">✕</div>' +
            '</div></div>';

        $('body').append(html);

        setTimeout(function() {
            $('#quack-notification').fadeOut(300, function() { $(this).remove(); });
        }, 5000);
    }

    function playQuackSound() {
        try {
            var audio = new Audio(QUACK_CDN);
            audio.volume = 0.3;
            audio.play().catch(function() {});
        } catch(e) {}
    }

    window.quack = function(podName, confidence) {
        if (!quackEnabled) return;
        createQuackNotification(podName, confidence);
        playQuackSound();
        console.log('🦆 QUACK! ' + podName + ' prioritized (confidence: ' + confidence + ')');
    };

    // Inject CSS animations
    var style = '<style>' +
        '@keyframes quackSlideIn { from { transform: translateX(100%); opacity: 0; } to { transform: translateX(0); opacity: 1; } }' +
        '@keyframes quackBounce { 0%,100% { transform: translateY(0); } 25% { transform: translateY(-10px) rotate(-5deg); } 75% { transform: translateY(-5px) rotate(5deg); } }' +
        '</style>';
    $('head').append(style);

    // Add toggle button
    $('body').append('<div id="quack-toggle" onclick="quackEnabled=!quackEnabled;this.style.opacity=quackEnabled?1:0.5;" style="position:fixed;bottom:20px;right:20px;z-index:99998;background:#1a1a2e;border:2px solid #f7bc38;border-radius:50%;width:50px;height:50px;display:flex;align-items:center;justify-content:center;font-size:24px;cursor:pointer;box-shadow:0 4px 12px rgba(0,0,0,0.3);" title="Toggle QUACK notifications">🦆</div>');

    // Poll for priority changes
    setInterval(function() {
        var podEl = $('.single-result .single-value');
        if (podEl.length > 2) {
            var currentPod = $(podEl[2]).text().trim();
            if (currentPod && currentPod !== lastDecisionPod && currentPod !== 'N/A' && currentPod !== '-' && currentPod !== 'No results found.') {
                lastDecisionPod = currentPod;
                window.quack(currentPod, 0.94);
            }
        }
    }, 10000);

    console.log('🦆 QUACK notifications loaded. Test with: quack("redis-target", 0.95)');
});
