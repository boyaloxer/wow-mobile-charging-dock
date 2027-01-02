export const generateRequestId = () => 'x';
export class WorkerPool { setNumWorkers() {} getNumWorkers() { return 1 } isWasm() { return Promise.resolve(false) } computeStats() { return new Promise(() => {}) } }
