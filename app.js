const { findStarModules, executeStarFile, deleteFile } = require('./helper');
const express = require('express');
const app = express();
const port = 3000;
const fs = require('fs');

app.use(express.json());

const starModules = findStarModules('star_modules');
const outputLocation = 'output\\res.gif';

let currentIndex = 0;

app.get('/', async (req, res) => {
    const currentStarModule = starModules[currentIndex];

    await executeStarFile(currentStarModule, outputLocation).catch(err => 
        console.log(err));

    res.setHeader('Content-Type', 'image/gif');
    const stream = fs.createReadStream(outputLocation);
    await stream.pipe(res);

    stream.on('end', () => {
        deleteFile(outputLocation);
    });

    currentIndex = (currentIndex + 1) % starModules.length;
});

app.listen(port, () => {
    console.log(`Example app listening at http://localhost:${port}`);
});