# sh make.sh <checkout of wowsims/forever> <tag> <out folder>; WOWSIMCLI: their command line program, which reads the .siml files
set -e
here=$(cd "$(dirname "$0")" && pwd)
node "$here/build.mjs" "$1" "$3/page.js"
node "$here/pack.mjs" "$1" "$2" "$3"
