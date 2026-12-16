#!/bin/sh
set -eu
./qali-ci -report report.xml -name TeamCity -key "teamcity-${QALI_BUILD_ID:?}"
