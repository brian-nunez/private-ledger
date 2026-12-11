import { send } from './api.js';

export function encodeBytes(bytes) {
  const blocks = [];
  for (let index = 0; index < bytes.length; index += 8192) {
    blocks.push(String.fromCharCode(...bytes.subarray(index, index + 8192)));
  }
  return btoa(blocks.join(''));
}

export function createImportFlow(request = send) {
  let previewed;
  let batchID;

  return {
    reset() {
      previewed = undefined;
      batchID = undefined;
    },
    async preview(input) {
      previewed = undefined;
      batchID = undefined;
      const locked = structuredClone(input);
      const result = await request('imports/diff', 'POST', locked);
      if (result.CanCommit) previewed = locked;
      return result;
    },
    async commit() {
      if (!previewed) throw new Error('Preview a valid import before confirming.');
      if (!batchID) {
        const staged = await request('imports/stage', 'POST', previewed);
        if (staged.Batch.State !== 'verified') {
          const messages = staged.Report?.Errors?.map(issue => issue.Message).join('; ');
          throw new Error(messages || 'The staged batch did not pass verification.');
        }
        batchID = staged.Batch.ID;
      }

      const committed = await request('imports/' + encodeURIComponent(batchID) + '/commit', 'POST');
      previewed = undefined;
      batchID = undefined;
      return committed;
    },
  };
}
