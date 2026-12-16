// load/k6-local.js: run k6 from the Mac (no cluster job, no NetworkPolicy in the way)
//   k6 run load/k6-local.js                        # dev: 30 VUs, 30m, like k6-job-dev.yaml
//   ENV=prod DURATION=5m VUS=10 k6 run load/k6-local.js
// Goes through the Envoy gateway on localhost:8080 (NodePort 30080). *.localtest.me resolves to
// 127.0.0.1, so this follows the same path as the browser. For dev that is Envoy -> KEDA HTTP
// interceptor -> hello-svc, which counts the requests and scales dev.
import http from 'k6/http';
import { check } from 'k6';

const env = __ENV.ENV || 'dev';
const url = __ENV.URL || `http://hello-${env}.localtest.me:8080/`;

export const options = {
  vus: Number(__ENV.VUS || 30),
  duration: __ENV.DURATION || '30m',
  thresholds: {
    http_req_failed: ['rate<0.01'],
    http_req_duration: ['p(95)<500'],
  },
};

export default function () {
  // 90s: the interceptor holds requests while a scaled-down dev starts a pod
  const r = http.get(url, { timeout: '90s' });
  check(r, { 'status 200': (x) => x.status === 200 });
}
