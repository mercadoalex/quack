// =============================================================================
// 🦆 QUACK Sound & Animation
// Plays a duck quack and shows a notification when the AI changes priority
// =============================================================================

(function() {
    'use strict';

    // Base64-encoded short quack sound (tiny WAV)
    var QUACK_SOUND_URL = 'data:audio/wav;base64,UklGRiQAAABXQVZFZm10IBAAAAABAAEARKwAAIhYAQACABAAZGF0YQAAAAA=';
    
    // Use a real quack sound from a CDN for better effect
    var QUACK_CDN = 'https://www.myinstants.com/media/sounds/quack.mp3';

    var lastDecisionTime = null;
    var quackEnabled = true;

    function createQuackNotification(podName, confidence) {
        // Remove existing notification
        var existing = document.getElementById('quack-notification');
        if (existing) existing.remove();

        var notification = document.createElement('div');
        notification.id = 'quack-notification';
        notification.innerHTML = [
            '<div class="quack-container">',
            '  <div class="quack-duck">🦆</div>',
            '  <div class="quack-text">',
            '    <strong>QUACK!</strong> Priority changed',
            '    <br><span class="quack-detail">' + podName + ' → HIGH PRIORITY (confidence: ' + Math.round(confidence * 100) + '%)</span>',
            '  </div>',
            '  <div class="quack-close" onclick="this.parentElement.parentElement.remove()">✕</div>',
            '</div>'
        ].join('');

        notification.style.cssText = [
            'position: fixed;',
            'top: 20px;',
            'right: 20px;',
            'z-index: 99999;',
            'animation: quackSlideIn 0.5s ease-out;'
        ].join('');

        document.body.appendChild(notification);

        // Auto-dismiss after 5 seconds
        setTimeout(function() {
            if (notification.parentElement) {
                notification.style.animation = 'quackSlideOut 0.3s ease-in forwards';
                setTimeout(function() { notification.remove(); }, 300);
            }
        }, 5000);
    }

    function playQuackSound() {
        try {
            var audio = new Audio(QUACK_CDN);
            audio.volume = 0.3;
            audio.play().catch(function() {
                // Browser blocked autoplay, that's fine
                console.log('🦆 Quack sound blocked by browser autoplay policy');
            });
        } catch(e) {
            console.log('🦆 Could not play quack sound');
        }
    }

    function quack(podName, confidence) {
        if (!quackEnabled) return;
        createQuackNotification(podName, confidence);
        playQuackSound();
        console.log('🦆 QUACK! ' + podName + ' prioritized (confidence: ' + confidence + ')');
    }

    // Inject CSS
    var style = document.createElement('style');
    style.textContent = [
        '@keyframes quackSlideIn {',
        '  from { transform: translateX(100%); opacity: 0; }',
        '  to { transform: translateX(0); opacity: 1; }',
        '}',
        '@keyframes quackSlideOut {',
        '  from { transform: translateX(0); opacity: 1; }',
        '  to { transform: translateX(100%); opacity: 0; }',
        '}',
        '@keyframes quackBounce {',
        '  0%, 100% { transform: translateY(0) rotate(0deg); }',
        '  25% { transform: translateY(-10px) rotate(-5deg); }',
        '  50% { transform: translateY(0) rotate(0deg); }',
        '  75% { transform: translateY(-5px) rotate(5deg); }',
        '}',
        '.quack-container {',
        '  display: flex;',
        '  align-items: center;',
        '  gap: 12px;',
        '  background: linear-gradient(135deg, #1a1a2e 0%, #16213e 100%);',
        '  border: 2px solid #f7bc38;',
        '  border-radius: 12px;',
        '  padding: 16px 20px;',
        '  box-shadow: 0 8px 32px rgba(247, 188, 56, 0.3);',
        '  min-width: 320px;',
        '  color: #fff;',
        '  font-family: -apple-system, BlinkMacSystemFont, sans-serif;',
        '}',
        '.quack-duck {',
        '  font-size: 40px;',
        '  animation: quackBounce 1s ease-in-out 3;',
        '}',
        '.quack-text {',
        '  flex: 1;',
        '  font-size: 14px;',
        '  line-height: 1.4;',
        '}',
        '.quack-text strong {',
        '  font-size: 16px;',
        '  color: #f7bc38;',
        '}',
        '.quack-detail {',
        '  color: #aaa;',
        '  font-size: 12px;',
        '}',
        '.quack-close {',
        '  cursor: pointer;',
        '  color: #666;',
        '  font-size: 18px;',
        '  padding: 4px;',
        '}',
        '.quack-close:hover { color: #fff; }',
        '',
        '/* Quack toggle button */',
        '.quack-toggle {',
        '  position: fixed;',
        '  bottom: 20px;',
        '  right: 20px;',
        '  z-index: 99998;',
        '  background: #1a1a2e;',
        '  border: 2px solid #f7bc38;',
        '  border-radius: 50%;',
        '  width: 50px;',
        '  height: 50px;',
        '  display: flex;',
        '  align-items: center;',
        '  justify-content: center;',
        '  font-size: 24px;',
        '  cursor: pointer;',
        '  box-shadow: 0 4px 12px rgba(0,0,0,0.3);',
        '  transition: transform 0.2s;',
        '}',
        '.quack-toggle:hover { transform: scale(1.1); }',
        '.quack-toggle.muted { opacity: 0.5; border-color: #666; }'
    ].join('\n');
    document.head.appendChild(style);

    // Add toggle button
    var toggle = document.createElement('div');
    toggle.className = 'quack-toggle';
    toggle.innerHTML = '🦆';
    toggle.title = 'Toggle QUACK notifications';
    toggle.onclick = function() {
        quackEnabled = !quackEnabled;
        toggle.className = quackEnabled ? 'quack-toggle' : 'quack-toggle muted';
        toggle.title = quackEnabled ? 'QUACK notifications ON' : 'QUACK notifications OFF';
    };
    document.body.appendChild(toggle);

    // Poll for new decisions (check every 10 seconds)
    function checkForNewDecisions() {
        // Use Splunk's REST API via the dashboard's search manager
        var searchQuery = '| rest /servicesNS/admin/search/search/jobs/export count=1 search="search index=scx_mus_metrics sourcetype=scx_mus:decision applied=true | head 1 | table _time selected_pods{}.pod_name confidence_score"';
        
        // Simpler approach: check the DOM for updates in the "Currently Prioritized Pod" panel
        var panels = document.querySelectorAll('.single-result .single-value');
        if (panels.length > 0) {
            var currentPod = panels[2] ? panels[2].textContent.trim() : '';
            var confidence = panels[3] ? parseFloat(panels[3].textContent) / 100 : 0.5;
            
            if (currentPod && currentPod !== lastDecisionTime && currentPod !== 'N/A' && currentPod !== '-') {
                lastDecisionTime = currentPod;
                quack(currentPod, confidence);
            }
        }
    }

    // Start polling after page loads
    setTimeout(function() {
        setInterval(checkForNewDecisions, 10000);
    }, 5000);

    // Expose for manual testing
    window.quack = quack;
    console.log('🦆 QUACK notifications loaded. Test with: quack("redis-target", 0.95)');

})();
