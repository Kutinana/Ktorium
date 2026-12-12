// Insert the standard scene layers immediately below a host's dialogue UI.
export function mountStage(root, dialogue) {
  const layers = document.createElement('template');
  layers.innerHTML = `
    <div data-stage="world" aria-hidden="true">
      <div data-stage="camera">
        <div class="ktory-picture" data-stage="bg"></div>
        <div class="ktory-portrait" data-stage="left"></div>
        <div class="ktory-portrait" data-stage="center"></div>
        <div class="ktory-portrait" data-stage="right"></div>
        <div class="ktory-picture" data-stage="cg"></div>
        <div class="ktory-overlay" data-stage="tint"></div>
      </div>
    </div>
    <div class="ktory-overlay" data-stage="cg-curtain" aria-hidden="true"></div>
    <div class="ktory-overlay" data-stage="bg-curtain" aria-hidden="true"></div>
    <div class="ktory-overlay" data-stage="mask" aria-hidden="true"></div>
    <div class="ktory-overlay" data-stage="cover" aria-hidden="true"></div>
    <div class="ktory-overlay" data-stage="flash" aria-hidden="true"></div>
  `;
  root.classList.add('ktory-stage');
  dialogue.dataset.stage = 'dialogue';
  dialogue.before(layers.content);
}
