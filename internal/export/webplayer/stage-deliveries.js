// Indices refer to this reply only. Never play a payload's declared tags:
// some may already have run before a wait, or belong to a restored beat.
export function* stageDeliveries(next, lastSequence = -1) {
  let main;
  for (const item of next.deliveryEvents) {
    if (item.clockResetIndex !== undefined) {
      yield {reset: next.clockResetRequests[item.clockResetIndex]};
    } else if (item.outputIndex === undefined && item.contextIndex === undefined) {
      yield {tags: item.tags, line: item.lineNumber, isMain: item.isMain};
    } else {
      const event = next.outputEvents[item.outputIndex ?? item.contextIndex];
      if (event.sequence <= lastSequence || event.sessionId !== next.sessionId) continue;
      // A reset or auxiliary output can split a single beat into several groups.
      const continuing = event === main;
      // A directive only replaces the cast when its first portrait arrives.
      const directive = event.payload?.stepType === 1;
      if (event.isMain && (!directive || item.tags.some(t => t.name.toLowerCase() === 'portrait'))) main = event;
      yield {event, continuing, partial: item.contextIndex !== undefined, tags: item.tags,
        line: (event.payload ?? event.choice)?.lineNumber, isMain: event.isMain};
    }
  }
}
