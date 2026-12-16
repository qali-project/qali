#!/bin/sh
set -eu
./qali-ci -report report.xml -name Jenkins -key "jenkins-${BUILD_TAG:?}"
