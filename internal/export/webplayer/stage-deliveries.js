function newDispatches(before, after) {
  const key = item => JSON.stringify([item.laneId, item.filePath, item.lineNumber, item.currentPayload?.presentationId, item.tags]);
  const previous = before.map(key);
  const current = after.map(key);
  let retained = Math.min(previous.length, current.length);
  while (retained && !current.slice(0, retained).every((item, index) => item === previous[previous.length - retained + index])) {
    retained--;
  }
  return after.slice(retained);
}

// Conditional and selected-option tags can occur between presentation outputs.
export function* stageDeliveries(previous, next, lastSequence = -1) {
  const before = previous?.sessionId === next.sessionId ? previous.recentLaneTags ?? [] : [];
  const dispatches = newDispatches(before, next.recentLaneTags ?? []);
  const unmatched = item => ({tags: item.tags, line: item.lineNumber, isMain: item.isMain});
  const outputs = next.outputEvents ?? [];
  for (const event of outputs) {
    if ((event.kind !== 0 && event.kind !== 'Content') || event.sequence <= lastSequence ||
        (event.sessionId && event.sessionId !== next.sessionId)) continue;
    const beat = event.payload ?? event.choice;
    const line = beat?.lineNumber;
    const location = dispatches.findIndex(item =>
      item.laneId === event.trackId && item.filePath === beat?.filePath && item.lineNumber === line);
    if (location >= 0) {
      for (const item of dispatches.splice(0, location)) yield unmatched(item);
      dispatches.shift();
    }
    yield {event, tags: beat?.tags, line, isMain: event.isMain};
  }
  if (!outputs.some(event => event.kind === 4 || event.kind === 'SnapshotRestored')) {
    for (const item of dispatches) yield unmatched(item);
  }
}
