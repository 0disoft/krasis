export const steps = ['move', 'click', 'wheel', 'repeat', 'release'];
export function arrow(state, event) {
  if (event.key !== 'ArrowRight') return state;
  event.preventDefault();
  if (event.type === 'keyup') {
    return state.held ? {...state, held:false, release:!!state.repeat} : state;
  }
  if (event.repeat) return state.held ? {...state, repeat:true} : state;
  return {...state, held:true, repeat:false, release:false};
}
