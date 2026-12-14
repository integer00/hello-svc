a)
around 40 sec down
5 min eviction period, prometheus died on the node cant tell
change eviction period for critical pods for faster shuffle
envoy also was in 1 replica, so it get hurt too and there was no way to access prod
b)
app noticed, trafic still goes without error, added grafana for future use
c)
plane stopped for 2 mins, prod works but only within cluster , cause mapping was down, hpa was working i think
k6 shows 0 bad requests
