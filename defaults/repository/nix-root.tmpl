# SPDX-License-Identifier: MIT
# Copyright (c) 2026 Arran Ubels (original packaging template material)
# Licence notice: https://github.com/arran4/pull-packager/blob/main/defaults/LICENSE
{ pkgs ? import <nixpkgs> { } }:
let
  recipes = pkgs.lib.filterAttrs
    (name: kind: kind == "directory" && builtins.pathExists (./packages + "/${name}/default.nix"))
    (builtins.readDir ./packages);
in
pkgs.lib.mapAttrs
  (name: _: pkgs.callPackage (./packages + "/${name}/default.nix") { })
  recipes
