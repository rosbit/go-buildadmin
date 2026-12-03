IMAGE_NAME="jm/go-buildadmin:latest"
IMAGE=go-buildadmin.tar.gz
SRC=./go-buildadmin
DEST=contents/bin/go-buildadmin
BUILD_CMD="docker build --platform linux/amd64 -t $IMAGE_NAME contents"
