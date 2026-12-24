#!/bin/sh
echo "hello from $(hostname) at $(date)" | tee /root/hello.txt
